// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

const attachmentsKept = 7 * 24 * time.Hour

// Leave room for base64 and the RPC envelope inside a 1 MiB frame.
const imageBudget = 768000

var ErrBadImage = errors.New("session: invalid or unsupported image")
var ErrSaveImage = errors.New("session: cannot store image")

// ImageFailure supplies the same reason for a rejected RPC and a deferred failure.
func ImageFailure(err error) (koewire.Text, bool) {
	switch {
	case errors.Is(err, ErrBadImage):
		return texts.SessionImageRefused(), true
	case errors.Is(err, provider.ErrImageChannel):
		return texts.SessionImageChannelUnsupported(), true
	case errors.Is(err, ErrSaveImage):
		return texts.SessionImageNotSaved(), true
	}
	return koewire.Text{}, false
}

func validateImages(images []koewire.PromptImage) error {
	left := imageBudget
	if len(images) > 16 {
		return ErrBadImage
	}
	for _, im := range images {
		left -= len(im.Data)
		if left < 0 {
			return ErrBadImage
		}
		var decode func(io.Reader) (image.Image, error)
		var config func(io.Reader) (image.Config, error)
		switch im.MimeType {
		case "image/png":
			decode, config = png.Decode, png.DecodeConfig
		case "image/jpeg":
			decode, config = jpeg.Decode, jpeg.DecodeConfig
		default:
			return ErrBadImage
		}
		c, err := config(bytes.NewReader(im.Data))
		if err != nil || c.Width <= 0 || c.Height <= 0 || c.Width > 16000000/c.Height {
			return ErrBadImage
		}
		if _, err := decode(bytes.NewReader(im.Data)); err != nil {
			return ErrBadImage
		}
	}
	return nil
}

func imageInput(ps provider.Session) bool {
	ch, ok := ps.(provider.ImageChannel)
	return ok && ch.ImageInput()
}

// References outlive the bytes. A provider may forget its live ID map on
// restart. Keep its transcript key alongside the client ID for that case.
type imageRecord struct {
	Message, Key, TerminalHash string
	Images                     []koewire.ChatImage
}

// The provider can replay at most HistoryItemLimit items. Load the
// bounded index once per session and replace it atomically on writes.
type imageIndex struct {
	records        []imageRecord
	byID, terminal map[string]imageRecord
}

func makeImageIndex(records []imageRecord) *imageIndex {
	x := &imageIndex{records: records, byID: map[string]imageRecord{}, terminal: map[string]imageRecord{}}
	for _, r := range records {
		x.byID[r.Message] = r
		if r.Key != "" {
			x.byID[r.Key] = r
		}
		if r.TerminalHash != "" {
			x.terminal[r.TerminalHash] = r
		}
	}
	return x
}

func (m *Manager) indexPath(id string) string {
	return filepath.Join(m.cfg.StateDir, "image-index", id, "index.json")
}

// imageMu protects the cache. Published indexes are immutable.
func (m *Manager) loadImageIndex(id string) (*imageIndex, error) {
	if x := m.imageIndexes[id]; x != nil {
		return x, nil
	}
	data, err := os.ReadFile(m.indexPath(id))
	var records []imageRecord
	if err == nil {
		if err := json.Unmarshal(data, &records); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if m.imageIndexes == nil {
		m.imageIndexes = map[string]*imageIndex{}
	}
	x := makeImageIndex(records)
	m.imageIndexes[id] = x
	return x, nil
}

func (m *Manager) forgetImages(id string) {
	if !ids.IsUUID(id) {
		return
	}
	m.imageMu.Lock()
	defer m.imageMu.Unlock()
	delete(m.imageIndexes, id)
	for _, dir := range []string{"attachments", "image-index"} {
		if err := os.RemoveAll(filepath.Join(m.cfg.StateDir, dir, id)); err != nil {
			m.cfg.Log.Warn("cannot remove session images", "session", id, "err", err)
		}
	}
}

func (m *Manager) removeImageBytes(id string, refs []koewire.ChatImage) {
	for _, ref := range refs {
		if ids.IsUUID(ref.ID) {
			_ = os.Remove(m.imagePath(id, ref))
		}
	}
}

func (m *Manager) imagePath(id string, ref koewire.ChatImage) string {
	ext := ".png"
	if ref.MimeType == "image/jpeg" {
		ext = ".jpg"
	}
	return filepath.Join(m.cfg.StateDir, "attachments", id, ref.ID+ext)
}

func (m *Manager) saveImageRecord(id string, r imageRecord) error {
	x, err := m.loadImageIndex(id)
	if err != nil {
		return ErrSaveImage
	}
	records := slices.DeleteFunc(slices.Clone(x.records), func(prev imageRecord) bool { return prev.Message == r.Message })
	records = append(records, r)
	records = records[max(0, len(records)-provider.HistoryItemLimit):]
	data, err := json.Marshal(records)
	if err != nil || os.MkdirAll(filepath.Dir(m.indexPath(id)), 0700) != nil || platform.WriteFileAtomic(m.indexPath(id), data) != nil {
		return ErrSaveImage
	}
	m.imageIndexes[id] = makeImageIndex(records)
	if prev, ok := x.byID[r.Message]; ok && prev.Message == r.Message {
		m.removeImageBytes(id, prev.Images)
	}
	return nil
}

// storeImagesLocked writes images to the session's folder, under names of the
// engine's own, and drops the ones past their time. imageMu is held.
func (m *Manager) storeImagesLocked(id string, images []koewire.PromptImage) ([]koewire.ChatImage, error) {
	if m.store != nil {
		if _, ok := m.store.Session(id); !ok {
			return nil, ErrNotFound
		}
	}
	root := filepath.Join(m.cfg.StateDir, "attachments")
	removeOldAttachments(root, m.cfg.Now().Add(-attachmentsKept))
	if err := os.MkdirAll(filepath.Join(root, id), 0700); err != nil {
		return nil, ErrSaveImage
	}
	var refs []koewire.ChatImage
	for _, im := range images {
		ref := koewire.ChatImage{ID: ids.UUID(), MimeType: im.MimeType, Size: int64(len(im.Data))}
		refs = append(refs, ref)
		if err := os.WriteFile(m.imagePath(id, ref), im.Data, 0600); err != nil {
			m.removeImageBytes(id, refs)
			return nil, ErrSaveImage
		}
	}
	return refs, nil
}

// SavePastedImages checks and saves the images a client pastes in a terminal
// of session id, as those of a prompt, and returns their files in order.
// discard removes them, for a paste that did not reach the terminal.
func (m *Manager) SavePastedImages(id string, images []koewire.PromptImage) (paths []string, discard func(), err error) {
	id = ids.Norm(id)
	if len(images) == 0 {
		return nil, nil, ErrBadImage
	}
	if err := validateImages(images); err != nil {
		return nil, nil, err
	}
	m.imageMu.Lock()
	defer m.imageMu.Unlock()
	refs, err := m.storeImagesLocked(id, images)
	if err != nil {
		return nil, nil, err
	}
	for _, ref := range refs {
		paths = append(paths, m.imagePath(id, ref))
	}
	return paths, func() { m.removeImageBytes(id, refs) }, nil
}

func (m *Manager) prepareImages(id string, ps provider.Session, p Prompt, out *provider.Prompt) ([]koewire.ChatImage, error) {
	if len(p.Images) == 0 {
		return nil, nil
	}
	if !imageInput(ps) {
		return nil, provider.ErrImageChannel
	}
	m.imageMu.Lock()
	defer m.imageMu.Unlock()
	refs, err := m.storeImagesLocked(id, p.Images)
	if err != nil {
		return nil, err
	}
	r := imageRecord{Message: p.MessageID, Images: refs}
	for i, im := range p.Images {
		out.Images = append(out.Images, provider.PromptImage{Path: m.imagePath(id, refs[i]), MIMEType: im.MimeType, Data: im.Data})
	}
	if terminal, ok := ps.(interface {
		ImageText(string, []provider.PromptImage) string
	}); ok {
		out.Text = terminal.ImageText(p.Text, out.Images)
		r.TerminalHash = provenance.Hash(out.Text)
	}
	if r.TerminalHash != "" {
		if err := m.saveImageRecord(id, r); err != nil {
			m.removeImageBytes(id, r.Images)
			return nil, err
		}
	} else {
		out.BindImages = func(key string) error {
			m.imageMu.Lock()
			defer m.imageMu.Unlock()
			r.Key = key
			if err := m.saveImageRecord(id, r); err != nil {
				return err
			}
			out.BindImages = nil
			return nil
		}
	}
	return r.Images, nil
}

func (m *Manager) restoreImages(id string, items []koewire.ChatItem) {
	if len(items) == 0 {
		return
	}
	m.imageMu.Lock()
	x, err := m.loadImageIndex(id)
	m.imageMu.Unlock()
	if err != nil || len(x.records) == 0 {
		return
	}
	for i := range items {
		it := &items[i]
		if it.User == nil {
			continue
		}
		r, ok := x.byID[it.ID]
		if !ok && len(x.terminal) > 0 {
			r, ok = x.terminal[provenance.Hash(it.User.Text)]
		}
		if !ok {
			continue
		}
		u := *it.User
		u.Images = r.Images
		if r.TerminalHash != "" && provenance.Hash(u.Text) == r.TerminalHash {
			lines := strings.Split(strings.TrimSpace(u.Text), "\n")
			u.Text = strings.TrimSpace(strings.Join(lines[:max(0, len(lines)-len(r.Images))], "\n"))
		}
		it.ID = r.Message
		it.User = &u
	}
}

func (m *Manager) ReadImage(id, key string) (*koewire.ChatImageResult, error) {
	id = ids.Norm(id)
	if _, ok := m.store.Session(id); !ok {
		return nil, ErrNotFound
	}
	if !ids.IsUUID(key) {
		return nil, ErrNotFound
	}
	for _, ext := range []string{".png", ".jpg"} {
		path := filepath.Join(m.cfg.StateDir, "attachments", id, key+ext)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > imageBudget || info.ModTime().Before(m.cfg.Now().Add(-attachmentsKept)) {
			break
		}
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return nil, err
		}
		return &koewire.ChatImageResult{Data: data}, nil
	}
	return &koewire.ChatImageResult{Data: []byte{}, Expired: true}, nil
}

// removeOldAttachments removes the images saved before cutoff, and the
// sessions' folders left empty.
func removeOldAttachments(root string, cutoff time.Time) {
	sessions, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, s := range sessions {
		if !s.IsDir() {
			continue
		}
		dir := filepath.Join(root, s.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		left := len(files)
		for _, f := range files {
			if info, err := f.Info(); err == nil && info.Mode().IsRegular() && info.ModTime().Before(cutoff) {
				if os.Remove(filepath.Join(dir, f.Name())) == nil {
					left--
				}
			}
		}
		if left == 0 {
			_ = os.Remove(dir)
		}
	}
}
