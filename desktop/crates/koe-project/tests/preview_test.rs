//! The folder of the preview copies: made and written chunk by chunk, read only when complete, removed with its tab
//! and at the start, never written outside its folder; and the own engine's files read where they are.

use koe_project::preview::{PreviewError, Previews, Served, COPIES_DIR, MAX_READ};

fn previews() -> (tempfile::TempDir, Previews) {
    let cache = tempfile::tempdir().unwrap();
    let previews = Previews::new(cache.path().join(COPIES_DIR));
    (cache, previews)
}

fn files_in(previews: &Previews) -> usize {
    walk(previews.copies())
}

fn walk(dir: &std::path::Path) -> usize {
    std::fs::read_dir(dir)
        .map(|entries| {
            entries
                .flatten()
                .map(|e| {
                    if e.path().is_dir() {
                        walk(&e.path())
                    } else {
                        1
                    }
                })
                .sum()
        })
        .unwrap_or(0)
}

#[test]
fn a_copy_is_written_chunk_by_chunk_with_its_name_and_is_read_only_when_complete() {
    let (_cache, previews) = previews();
    let copy = previews
        .create("informe.docx", "application/octet-stream")
        .unwrap();
    assert!(copy.path.ends_with("informe.docx"));
    assert!(copy.path.starts_with(previews.copies().to_str().unwrap()));

    assert_eq!(previews.append(&copy.id, 0, b"hola, ").unwrap(), 6);
    assert_eq!(previews.append(&copy.id, 6, b"mundo").unwrap(), 11);
    // Not readable while it is being written.
    assert!(matches!(
        previews.read(&copy.id, 0, 4),
        Err(PreviewError::Unknown(_))
    ));
    assert_eq!(previews.serve(&copy.id, None), Served::NotFound);

    let done = previews.finish(&copy.id).unwrap();
    assert_eq!(done.path, copy.path);
    assert_eq!(std::fs::read(&copy.path).unwrap(), b"hola, mundo");
    // Read-only: no write permission for anyone. That the system then refuses to open it for writing is the
    // system's part, and depends on who runs the test (root, as in the Linux check's container, may write anyway).
    assert!(std::fs::metadata(&copy.path)
        .unwrap()
        .permissions()
        .readonly());
    // No more chunks once complete.
    assert!(matches!(
        previews.append(&copy.id, 11, b"!"),
        Err(PreviewError::OutOfPlace(_))
    ));
}

#[test]
fn a_chunk_out_of_place_is_refused_and_the_copy_stays_as_it_was() {
    let (_cache, previews) = previews();
    let copy = previews
        .create("a.bin", "application/octet-stream")
        .unwrap();
    previews.append(&copy.id, 0, b"abc").unwrap();
    assert!(matches!(
        previews.append(&copy.id, 0, b"abc"),
        Err(PreviewError::OutOfPlace(_))
    ));
    assert!(matches!(
        previews.append(&copy.id, 5, b"x"),
        Err(PreviewError::OutOfPlace(_))
    ));
    previews.finish(&copy.id).unwrap();
    assert_eq!(std::fs::read(&copy.path).unwrap(), b"abc");
}

#[test]
fn two_files_of_the_same_name_get_a_copy_each() {
    let (_cache, previews) = previews();
    let a = previews.create("README.pdf", "application/pdf").unwrap();
    let b = previews.create("README.pdf", "application/pdf").unwrap();
    assert_ne!(a.id, b.id);
    assert_ne!(a.path, b.path);
    previews.append(&a.id, 0, b"A").unwrap();
    previews.append(&b.id, 0, b"B").unwrap();
    previews.finish(&a.id).unwrap();
    previews.finish(&b.id).unwrap();
    assert_eq!(std::fs::read(&a.path).unwrap(), b"A");
    assert_eq!(std::fs::read(&b.path).unwrap(), b"B");
}

#[test]
fn nothing_is_written_outside_the_folder_of_the_copies() {
    let (cache, previews) = previews();
    for name in [
        "../fuera.txt",
        "../../fuera.txt",
        "a/b.txt",
        "/tmp/fuera.txt",
        "..",
        ".",
        "",
    ] {
        assert_eq!(
            previews.create(name, "text/plain"),
            Err(PreviewError::BadName(name.to_owned())),
            "{name}"
        );
    }
    assert!(!cache.path().join("fuera.txt").exists());
    assert_eq!(files_in(&previews), 0);
    assert!(matches!(
        previews.append("nope", 0, b"x"),
        Err(PreviewError::Unknown(_))
    ));
}

#[test]
fn a_copy_is_removed_complete_or_not() {
    let (_cache, previews) = previews();
    let partial = previews.create("largo.mp4", "video/mp4").unwrap();
    previews.append(&partial.id, 0, &[0; 1024]).unwrap();
    let complete = previews.create("doc.pdf", "application/pdf").unwrap();
    previews.append(&complete.id, 0, b"%PDF").unwrap();
    previews.finish(&complete.id).unwrap();
    assert_eq!(files_in(&previews), 2);

    previews.remove(&partial.id);
    previews.remove(&complete.id);
    assert_eq!(files_in(&previews), 0);
    assert!(!std::path::Path::new(&complete.path).exists());
    assert_eq!(previews.serve(&complete.id, None), Served::NotFound);
    // Again, or an unknown id: nothing.
    previews.remove(&complete.id);
    previews.remove("nope");
}

#[test]
fn the_copies_left_by_an_earlier_run_are_removed_at_the_start() {
    let cache = tempfile::tempdir().unwrap();
    let folder = cache.path().join(COPIES_DIR);
    let earlier = Previews::new(folder.clone());
    let copy = earlier.create("viejo.pdf", "application/pdf").unwrap();
    earlier.append(&copy.id, 0, b"%PDF").unwrap();
    earlier.finish(&copy.id).unwrap();
    let partial = earlier.create("a medias.mp4", "video/mp4").unwrap();
    earlier.append(&partial.id, 0, b"xx").unwrap();
    drop(earlier); // a crash: nothing removed

    let now = Previews::new(folder);
    assert_eq!(files_in(&now), 2);
    now.clear();
    assert_eq!(files_in(&now), 0);
    // A copy made after the start is kept until its tab closes.
    let fresh = now.create("nuevo.pdf", "application/pdf").unwrap();
    assert!(std::path::Path::new(&fresh.path).exists());
}

#[test]
fn an_own_engine_file_is_read_where_it_is_and_never_removed() {
    let project = tempfile::tempdir().unwrap();
    let file = project.path().join("manual.pdf");
    std::fs::write(&file, b"0123456789").unwrap();
    let (_cache, previews) = previews();

    let id = previews
        .allow(file.to_str().unwrap(), "application/pdf")
        .unwrap();
    let range = previews.read(&id, 2, 3).unwrap();
    assert_eq!(
        (range.start, range.bytes.as_slice(), range.size),
        (2, &b"234"[..], 10)
    );
    assert_eq!(previews.read(&id, 8, 100).unwrap().bytes, b"89");
    assert_eq!(previews.read(&id, 50, 100).unwrap().bytes, b"");
    previews.remove(&id);
    assert!(file.exists());
    assert_eq!(files_in(&previews), 0);
    assert!(matches!(
        previews.read(&id, 0, 1),
        Err(PreviewError::Unknown(_))
    ));

    assert!(matches!(
        previews.allow("relativo.pdf", "application/pdf"),
        Err(PreviewError::NotFile(_))
    ));
    let folder = project.path().to_str().unwrap();
    assert!(matches!(
        previews.allow(folder, "application/pdf"),
        Err(PreviewError::NotFile(_))
    ));
}

#[test]
fn the_scheme_serves_ranges_of_an_open_file_and_nothing_else() {
    let project = tempfile::tempdir().unwrap();
    let file = project.path().join("demo.mp4");
    std::fs::write(&file, b"abcdefghij").unwrap();
    let (_cache, previews) = previews();
    let id = previews.allow(file.to_str().unwrap(), "video/mp4").unwrap();

    assert_eq!(
        previews.serve(&id, Some("bytes=2-4")),
        Served::Part {
            start: 2,
            bytes: b"cde".to_vec(),
            size: 10,
            mime: "video/mp4".into()
        }
    );
    // A video is never served whole: without `Range` it gets its first part.
    assert_eq!(
        previews.serve(&id, None),
        Served::Part {
            start: 0,
            bytes: b"abcdefghij".to_vec(),
            size: 10,
            mime: "video/mp4".into()
        }
    );
    let image = project.path().join("foto.png");
    std::fs::write(&image, b"png").unwrap();
    let image = previews
        .allow(image.to_str().unwrap(), "image/png")
        .unwrap();
    assert_eq!(
        previews.serve(&image, None),
        Served::Whole {
            bytes: b"png".to_vec(),
            mime: "image/png".into()
        }
    );
    assert_eq!(
        previews.serve(&id, Some("bytes=20-")),
        Served::Unsatisfiable { size: 10 }
    );
    assert_eq!(previews.serve("nope", Some("bytes=0-")), Served::NotFound);
}

#[test]
fn an_open_range_of_a_big_file_gives_at_most_one_read() {
    let project = tempfile::tempdir().unwrap();
    let file = project.path().join("largo.mp4");
    let size = MAX_READ * 2 + 7;
    std::fs::File::create(&file).unwrap().set_len(size).unwrap();
    let (_cache, previews) = previews();
    let id = previews.allow(file.to_str().unwrap(), "video/mp4").unwrap();
    match previews.serve(&id, Some("bytes=0-")) {
        Served::Part {
            start,
            bytes,
            size: total,
            ..
        } => {
            assert_eq!((start, bytes.len() as u64, total), (0, MAX_READ, size));
        }
        other => panic!("{other:?}"),
    }
    assert_eq!(
        previews.read(&id, 0, u64::MAX).unwrap().bytes.len() as u64,
        MAX_READ
    );
}
