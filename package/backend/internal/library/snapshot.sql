CREATE TABLE snapshot_meta (
    version TEXT NOT NULL
) STRICT;

CREATE TABLE platforms (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    color TEXT NOT NULL,
    icon TEXT NOT NULL,
    url TEXT NOT NULL,
    author_url TEXT NOT NULL,
    position INTEGER NOT NULL UNIQUE,
    builtin INTEGER NOT NULL CHECK(builtin IN (0,1)),
    revision INTEGER NOT NULL CHECK(revision>0)
) STRICT, WITHOUT ROWID;

CREATE TABLE authors (
    id TEXT PRIMARY KEY,
    platform_id TEXT NOT NULL REFERENCES platforms(id),
    position INTEGER NOT NULL UNIQUE,
    handle TEXT NOT NULL,
    remote_id TEXT,
    name TEXT NOT NULL,
    bio TEXT NOT NULL,
    url TEXT NOT NULL,
    avatar TEXT NOT NULL,
    header TEXT NOT NULL,
    cover TEXT NOT NULL,
    crop REAL NOT NULL,
    edited TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK(revision>0),
    UNIQUE(platform_id,remote_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE posts (
    id TEXT PRIMARY KEY,
    author_id TEXT NOT NULL REFERENCES authors(id),
    remote_id TEXT,
    source_url TEXT,
    title TEXT NOT NULL,
    subtitle TEXT NOT NULL,
    published_at INTEGER NOT NULL,
    archived_at INTEGER NOT NULL,
    cover_id TEXT,
    body TEXT NOT NULL,
    language TEXT NOT NULL,
    source_hash TEXT,
    fingerprint TEXT,
    source_updated_at INTEGER,
    parser_version INTEGER,
    local_modified INTEGER NOT NULL CHECK(local_modified IN (0,1)),
    edited_at INTEGER,
    revision INTEGER NOT NULL CHECK(revision>0),
    text_revision INTEGER NOT NULL CHECK(text_revision>0),
    UNIQUE(author_id,remote_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE post_keys (
    post_id TEXT NOT NULL REFERENCES posts(id),
    kind TEXT NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    labels TEXT,
    PRIMARY KEY(post_id,key)
) STRICT, WITHOUT ROWID;

CREATE TABLE files (
    id TEXT PRIMARY KEY,
    author_id TEXT NOT NULL REFERENCES authors(id),
    post_id TEXT REFERENCES posts(id),
    role TEXT NOT NULL,
    kind TEXT NOT NULL,
    mime TEXT NOT NULL,
    name TEXT NOT NULL,
    extension TEXT NOT NULL,
    size INTEGER NOT NULL CHECK(size>=0),
    width INTEGER,
    height INTEGER,
    duration_ms INTEGER,
    sample_hash TEXT NOT NULL,
    crc32 INTEGER NOT NULL CHECK(crc32 BETWEEN 0 AND 4294967295),
    source_id TEXT,
    position INTEGER,
    image_position INTEGER,
    note_revision INTEGER NOT NULL CHECK(note_revision>0),
    alt TEXT NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE notes (
    file_id TEXT NOT NULL REFERENCES files(id),
    position INTEGER NOT NULL,
    data TEXT NOT NULL,
    PRIMARY KEY(file_id,position)
) STRICT, WITHOUT ROWID;

CREATE TABLE favorites (
    id TEXT PRIMARY KEY,
    post_id TEXT NOT NULL REFERENCES posts(id),
    file_id TEXT UNIQUE REFERENCES files(id),
    added_at INTEGER NOT NULL,
    batch_order INTEGER NOT NULL,
    position INTEGER
) STRICT, WITHOUT ROWID;

CREATE TABLE view_prefs (
    scope TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT, WITHOUT ROWID;
