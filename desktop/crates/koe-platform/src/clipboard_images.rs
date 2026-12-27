//! Only native clipboard formats. A path copied as plain text never opens a file.
use std::path::PathBuf;
use std::sync::Mutex;
use std::time::{Duration, Instant};

#[derive(Default)]
struct DropState {
    id: u64,
    pending: Option<(Instant, Vec<PathBuf>)>,
}

#[derive(Default)]
pub(crate) struct Drops(Mutex<DropState>);

// GTK drag signals already use logical widget coordinates. WebView2's
// ScreenToClient result is in device pixels, despite the shared Tauri type.
fn page_position(x: f64, y: f64, physical: bool, scale: f64) -> (f64, f64) {
    if physical {
        (x / scale, y / scale)
    } else {
        (x, y)
    }
}

impl Drops {
    // No path can be supplied from JavaScript. Only the most recent drop
    // can be claimed, once, after hit testing the field in CSS coordinates.
    pub(crate) fn receive(
        &self,
        event: &tauri::DragDropEvent,
        scale: f64,
    ) -> Option<(u64, f64, f64)> {
        let tauri::DragDropEvent::Drop { paths, position } = event else {
            return None;
        };
        let mut state = self.0.lock().ok()?;
        state.id += 1;
        state.pending = Some((Instant::now(), paths.clone()));
        let (x, y) = page_position(position.x, position.y, cfg!(windows), scale);
        Some((state.id, x, y))
    }

    pub(crate) fn take(&self, id: u64) -> Option<Contents> {
        let mut state = self.0.lock().ok()?;
        if state.id != id {
            return None;
        }
        let (at, files) = state.pending.take()?;
        (at.elapsed() < Duration::from_secs(5)).then_some(Contents::Files(files))
    }
}

pub(crate) enum Contents {
    Files(Vec<PathBuf>),
    Pixels(Vec<u8>),
}

fn is_image(path: &std::path::Path) -> bool {
    let Some(ext) = path.extension().and_then(|v| v.to_str()) else {
        return false;
    };
    matches!(
        ext.to_ascii_lowercase().as_str(),
        "png" | "jpg" | "jpeg" | "webp" | "gif" | "bmp" | "heif" | "heic"
    )
}

impl Contents {
    pub(crate) fn read(self) -> Result<Vec<u8>, String> {
        let paths = match self {
            Self::Pixels(bytes) => return Ok(bytes),
            Self::Files(paths) => paths,
        };
        let mut output = Vec::new();
        for path in paths.into_iter().take(17) {
            if !is_image(&path) {
                continue;
            }
            let meta = path.symlink_metadata().map_err(|e| e.to_string())?;
            if !meta.is_file() || meta.len() + output.len() as u64 > 64 * 1024 * 1024 {
                return Err("invalid image".into());
            }
            let data = std::fs::read(path).map_err(|e| e.to_string())?;
            output.extend_from_slice(&(data.len() as u32).to_le_bytes());
            output.extend_from_slice(&data);
        }
        Ok(output)
    }
}

#[cfg(target_os = "linux")]
pub(crate) fn request(reply: tokio::sync::oneshot::Sender<Contents>) {
    use gtk::gio::prelude::*;
    let clipboard = gtk::Clipboard::get(&gtk::gdk::SELECTION_CLIPBOARD);
    clipboard.request_uris(move |clipboard, uris| {
        let files: Vec<_> = uris
            .iter()
            .filter(|u| u.starts_with("file:///"))
            .filter_map(|u| gtk::gio::File::for_uri(u).path())
            .filter(|p| is_image(p))
            .collect();
        if !files.is_empty() {
            let _ = reply.send(Contents::Files(files));
        } else {
            clipboard.request_text(move |clipboard, text| {
                if text.is_some_and(|t| !t.is_empty()) {
                    // A mixed clipboard's text belongs to WebKit's own paste.
                    let _ = reply.send(Contents::Files(Vec::new()));
                    return;
                }
                clipboard.request_image(move |_, image| {
                    let pixels = image.map(|p| {
                        (
                            p.read_pixel_bytes(),
                            p.has_alpha(),
                            p.width(),
                            p.height(),
                            p.rowstride(),
                        )
                    });
                    tauri::async_runtime::spawn_blocking(move || {
                        let mut data = Vec::new();
                        if let Some(bytes) =
                            pixels.and_then(|(bytes, alpha, width, height, stride)| {
                                gtk::gdk_pixbuf::Pixbuf::from_bytes(
                                    &bytes,
                                    gtk::gdk_pixbuf::Colorspace::Rgb,
                                    alpha,
                                    8,
                                    width,
                                    height,
                                    stride,
                                )
                                .save_to_bufferv("png", &[])
                                .ok()
                            })
                        {
                            data.extend_from_slice(&(bytes.len() as u32).to_le_bytes());
                            data.extend_from_slice(&bytes);
                        }
                        let _ = reply.send(Contents::Pixels(data));
                    });
                });
            });
        }
    });
}

#[cfg(windows)]
pub(crate) fn files() -> Contents {
    use std::os::windows::ffi::OsStringExt;
    use windows_sys::Win32::System::DataExchange::{
        CloseClipboard, GetClipboardData, OpenClipboard,
    };
    use windows_sys::Win32::UI::Shell::DragQueryFileW;
    let mut files = Vec::new();
    // SAFETY: the clipboard owns CF_HDROP until CloseClipboard. Query the size
    // including room for the terminator before filling each UTF-16 buffer.
    unsafe {
        if OpenClipboard(std::ptr::null_mut()) != 0 {
            let drop = GetClipboardData(15);
            if !drop.is_null() {
                for i in 0..DragQueryFileW(drop, u32::MAX, std::ptr::null_mut(), 0).min(17) {
                    let size = DragQueryFileW(drop, i, std::ptr::null_mut(), 0) + 1;
                    let mut buf = vec![0; size as usize];
                    let n = DragQueryFileW(drop, i, buf.as_mut_ptr(), size);
                    files.push(std::ffi::OsString::from_wide(&buf[..n as usize]).into());
                }
            }
            CloseClipboard();
        }
    }
    Contents::Files(files)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn native_coordinates_hit_the_same_field_at_both_scales() {
        for scale in [1., 2.] {
            assert_eq!(page_position(120., 180., false, scale), (120., 180.));
            assert_eq!(
                page_position(120. * scale, 180. * scale, true, scale),
                (120., 180.)
            );
        }
    }

    #[test]
    fn native_drop_reads_only_the_claimed_image_once() {
        let dir = tempfile::tempdir().unwrap();
        let image = dir.path().join("photo.png");
        std::fs::write(&image, [137, 80, 78, 71]).unwrap();
        let drops = Drops::default();
        let event = tauri::DragDropEvent::Drop {
            paths: vec![dir.path().join("doc.pdf"), image],
            position: tauri::PhysicalPosition::new(240., 360.),
        };
        let (id, x, y) = drops.receive(&event, 1.).unwrap();
        assert_eq!((x, y), (240., 360.));
        assert!(drops.take(id + 1).is_none());
        assert_eq!(
            drops.take(id).unwrap().read().unwrap(),
            [4, 0, 0, 0, 137, 80, 78, 71]
        );
        assert!(drops.take(id).is_none());
    }

    #[test]
    fn only_image_files_are_framed() {
        let dir = tempfile::tempdir().unwrap();
        let image = dir.path().join("photo.PNG");
        std::fs::write(&image, [42]).unwrap();
        let data = Contents::Files(vec![dir.path().join("note.txt"), image])
            .read()
            .unwrap();
        assert_eq!(data, [1, 0, 0, 0, 42]);
    }
}
