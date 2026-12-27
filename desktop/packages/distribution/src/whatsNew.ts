/*
 * What's new in the desktop app (the Mac's apple/Shared/WhatsNew/WhatsNewTracker.swift): the release notes of its own
 * versions, one Markdown file per version and language in whatsnew/ (`whatsnew-<version>.<en|es>.md`), shown once
 * after an update (the notes of up to three versions newer than the last one seen), never on a fresh install, and
 * always from Help › What's new.
 */
import { StateValue, type ReadonlyState } from "@koe/koewire-client";
import type { FeatureStore } from "@koe/shell";
import { compareVersions } from "./engineVersions";

/** One version's notes, in both languages. */
export interface WhatsNewRelease {
  readonly version: string;
  readonly notes: { readonly en: string; readonly es?: string };
}

/** The key of the distribution's store with the last version whose notes were shown, or the one installed fresh. */
export const WHATS_NEW_SEEN_KEY = "whatsNewLastSeenVersion";

/** An update can skip versions; more than this many would be a wall. */
export const MAX_RELEASES_SHOWN = 3;

const NOTES_FILE = /whatsnew-(\d+(?:\.\d+)*)\.(en|es)\.md$/;

/** The releases in `files` (path → text), newest first; a version without English notes is left out. */
export function releasesOf(files: Readonly<Record<string, string>>): WhatsNewRelease[] {
  const byVersion = new Map<string, { en?: string; es?: string }>();
  for (const [path, text] of Object.entries(files)) {
    const match = NOTES_FILE.exec(path);
    if (match === null) continue;
    const version = match[1] ?? "";
    const entry = byVersion.get(version) ?? {};
    if (match[2] === "es") entry.es = text;
    else entry.en = text;
    byVersion.set(version, entry);
  }
  const releases: WhatsNewRelease[] = [];
  for (const [version, notes] of byVersion) {
    if (notes.en !== undefined) releases.push({ version, notes: { en: notes.en, ...(notes.es === undefined ? {} : { es: notes.es }) } });
  }
  return releases.sort((a, b) => compareVersions(b.version, a.version) ?? 0);
}

/** The release notes bundled with the app, newest first. */
export const WHATS_NEW_RELEASES: readonly WhatsNewRelease[] = releasesOf(
  import.meta.glob<string>("../whatsnew/whatsnew-*.md", { query: "?raw", import: "default", eager: true }),
);

/** A release's notes in `language` (English for any other, or when they are missing). */
export function releaseNotes(release: WhatsNewRelease, language: string): string {
  return language.startsWith("es") ? (release.notes.es ?? release.notes.en) : release.notes.en;
}

/**
 * The releases to show at this launch, newest first, and records the current version as seen when there is
 * nothing to show. `freshInstall`: nothing says the app was used before (the welcome was never completed).
 *
 * - With a last seen version older than the current one: the notes of the versions after it, up to the current one,
 *   at most {@link MAX_RELEASES_SHOWN}.
 * - With none, after an earlier use (an update from a version before these notes): the newest notes only.
 * - A fresh install shows nothing: the welcome covers it.
 */
export function releasesToShow(
  store: FeatureStore,
  current: string | null,
  freshInstall: boolean,
  releases: readonly WhatsNewRelease[] = WHATS_NEW_RELEASES,
): WhatsNewRelease[] {
  if (current === null || compareVersions(current, current) === null) return [];
  const shipped = releases.filter((release) => (compareVersions(release.version, current) ?? 1) <= 0);
  const seen = store.get<string>(WHATS_NEW_SEEN_KEY);
  let pending: WhatsNewRelease[] = [];
  if (seen !== undefined && compareVersions(seen, current) !== null) {
    if ((compareVersions(seen, current) ?? 0) >= 0) return [];
    pending = shipped.filter((release) => (compareVersions(release.version, seen) ?? 0) > 0).slice(0, MAX_RELEASES_SHOWN);
  } else if (!freshInstall) {
    pending = shipped.slice(0, 1);
  }
  if (pending.length === 0) store.set(WHATS_NEW_SEEN_KEY, current);
  return pending;
}

/**
 * The notes Help › What's new shows: the current version's, or the newest that has notes (a version without notes of
 * its own, or one that cannot be read).
 */
export function latestRelease(current: string | null, releases: readonly WhatsNewRelease[] = WHATS_NEW_RELEASES): WhatsNewRelease | undefined {
  if (current !== null) {
    const own = releases.find((release) => compareVersions(release.version, current) === 0);
    if (own !== undefined) return own;
    const older = releases.find((release) => (compareVersions(release.version, current) ?? 1) <= 0);
    if (older !== undefined) return older;
  }
  return releases[0];
}

/** What the What's new dialog shows: the releases, and whether the current version has notes of its own. */
export interface WhatsNewShown {
  readonly releases: readonly WhatsNewRelease[];
  readonly ownNotes: boolean;
}

const shown = new StateValue<WhatsNewShown>({ releases: [], ownNotes: true });

export const whatsNewShown: ReadonlyState<WhatsNewShown> = shown;

/** Puts these releases' notes in the What's new dialog (an empty list shows its empty text). */
export function presentReleases(releases: readonly WhatsNewRelease[], ownNotes = true): void {
  shown.set({ releases, ownNotes });
}

/** Help › What's new: the current version's notes, or the latest's, saying so. */
export function presentLatest(current: string | null, releases: readonly WhatsNewRelease[] = WHATS_NEW_RELEASES): void {
  const latest = latestRelease(current, releases);
  const own = latest !== undefined && current !== null && compareVersions(latest.version, current) === 0;
  presentReleases(latest === undefined ? [] : [latest], own);
}

/**
 * At the app's start: the notes newer than the last version seen, shown once. The version counts as seen when the
 * notes are shown. Returns the releases it showed.
 */
export function presentWhatsNewAtLaunch(
  store: FeatureStore,
  current: string | null,
  freshInstall: boolean,
  show: (releases: readonly WhatsNewRelease[]) => void,
  releases: readonly WhatsNewRelease[] = WHATS_NEW_RELEASES,
): readonly WhatsNewRelease[] {
  const pending = releasesToShow(store, current, freshInstall, releases);
  if (pending.length === 0 || current === null) return [];
  show(pending);
  store.set(WHATS_NEW_SEEN_KEY, current);
  return pending;
}
