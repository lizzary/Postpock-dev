-- PostPock files have their own application id ("PPOK"). The whole script
-- runs in one transaction, and only for a newly created file.
PRAGMA application_id = 0x50504F4B;

-- The defaults stay separate from the user's display overrides.
CREATE VIEW builtin_platforms(id, name, color, icon, url, author_url, position) AS VALUES
    ('fanbox',  'Fanbox',  '#0096FA', 'fanbox',  'https://www.fanbox.cc/',   'https://www.fanbox.cc/@{id}',    0),
    ('x',       'X',       '#14171A', 'x',       'https://x.com/',           'https://x.com/{id}',             1),
    ('fantia',  'Fantia',  '#E95780', 'fantia',  'https://fantia.jp/',       'https://fantia.jp/fanclubs/{id}',2),
    ('patreon', 'Patreon', '#FF424D', 'patreon', 'https://www.patreon.com/', 'https://www.patreon.com/{id}',   3);

CREATE TABLE platforms (
    pk INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    color TEXT NOT NULL DEFAULT '',
    icon TEXT NOT NULL DEFAULT '',
    url TEXT NOT NULL DEFAULT '',
    author_url TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL DEFAULT 0,
    builtin INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 1
);
INSERT INTO platforms(id,name,color,icon,url,author_url,position,builtin)
    SELECT *,1 FROM builtin_platforms;

CREATE TABLE authors (
    pk INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    platform_id INTEGER NOT NULL REFERENCES platforms(pk) ON DELETE CASCADE,
    position INTEGER,
    handle TEXT NOT NULL DEFAULT '',
    remote_id TEXT,
    name TEXT NOT NULL,
    bio TEXT NOT NULL DEFAULT '',
    url TEXT NOT NULL DEFAULT '',
    avatar TEXT NOT NULL DEFAULT '',
    header TEXT NOT NULL DEFAULT '',
    cover TEXT NOT NULL DEFAULT '',
    crop REAL NOT NULL DEFAULT 0.5,
    edited TEXT NOT NULL DEFAULT '[]',
    revision INTEGER NOT NULL DEFAULT 1,
    UNIQUE(platform_id, remote_id)
);

-- Deleted rows can be restored with their original integer keys. AUTOINCREMENT
-- keeps those keys (and their FTS and vector rowids) from being reused.
CREATE TABLE posts (
    pk INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    author_id INTEGER NOT NULL REFERENCES authors(pk) ON DELETE CASCADE,
    remote_id TEXT,
    source_url TEXT,
    title TEXT NOT NULL,
    subtitle TEXT NOT NULL DEFAULT '',
    title_key TEXT NOT NULL,
    published_at INTEGER NOT NULL,
    archived_at INTEGER NOT NULL,
    cover_id TEXT,
    body TEXT NOT NULL,
    language TEXT NOT NULL,
    source_hash TEXT,
    fingerprint TEXT,
    local_modified INTEGER NOT NULL DEFAULT 0,
    edited_at INTEGER,
    revision INTEGER NOT NULL DEFAULT 1,
    text_revision INTEGER NOT NULL DEFAULT 1,
    last_viewed_at INTEGER,
    UNIQUE(author_id, remote_id)
);
CREATE INDEX posts_published ON posts(author_id, published_at, id);
CREATE INDEX posts_archived ON posts(author_id, archived_at, id);
CREATE INDEX posts_title ON posts(author_id, title_key, id);

CREATE TABLE post_keys (
    post_id INTEGER NOT NULL REFERENCES posts(pk) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    labels TEXT,
    PRIMARY KEY(post_id, key)
);

CREATE TABLE files (
    pk INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    author_id INTEGER NOT NULL REFERENCES authors(pk) ON DELETE CASCADE,
    post_id INTEGER REFERENCES posts(pk) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'attachment',
    kind TEXT NOT NULL DEFAULT 'attachment',
    mime TEXT NOT NULL DEFAULT 'application/octet-stream',
    name TEXT NOT NULL DEFAULT '',
    extension TEXT NOT NULL DEFAULT '',
    size INTEGER NOT NULL,
    width INTEGER,
    height INTEGER,
    duration_ms INTEGER,
    sample_hash TEXT,
    crc32 INTEGER,
    source_id TEXT,
    position INTEGER,
    image_position INTEGER,
    note_revision INTEGER NOT NULL DEFAULT 1,
    alt TEXT NOT NULL DEFAULT ''
);
CREATE INDEX files_author ON files(author_id, role, size);
CREATE INDEX files_post ON files(post_id, position);
CREATE INDEX files_sample ON files(sample_hash, size);

-- The public target id is also the key for a manual ordering. A file
-- reference cascades even when just one attachment leaves an article.
CREATE TABLE favorites (
    id TEXT PRIMARY KEY,
    post_id INTEGER NOT NULL REFERENCES posts(pk) ON DELETE CASCADE,
    file_id INTEGER UNIQUE REFERENCES files(pk) ON DELETE CASCADE,
    added_at INTEGER NOT NULL,
    batch_order INTEGER NOT NULL,
    position INTEGER,
    removed_at INTEGER
);
CREATE INDEX favorites_post ON favorites(post_id);
CREATE INDEX favorites_expiry ON favorites(removed_at) WHERE removed_at IS NOT NULL;
CREATE INDEX favorites_added ON favorites(added_at DESC,batch_order,id) WHERE removed_at IS NULL;

CREATE TABLE deleted_posts (
    token TEXT NOT NULL,
    post_id TEXT NOT NULL,
    author_id INTEGER NOT NULL REFERENCES authors(pk) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL,
    data BLOB NOT NULL,
    PRIMARY KEY(token, post_id)
);
CREATE INDEX deleted_expiry ON deleted_posts(expires_at);
CREATE INDEX deleted_author ON deleted_posts(author_id);

CREATE TABLE file_texts (
    file_id INTEGER PRIMARY KEY REFERENCES files(pk) ON DELETE CASCADE,
    text TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    reason TEXT
);

CREATE TABLE notes (
    pk INTEGER PRIMARY KEY AUTOINCREMENT,
    file_id INTEGER NOT NULL REFERENCES files(pk) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    data TEXT NOT NULL,
    UNIQUE(file_id, position)
);

-- What an author has posted, as the platform listed it last. Only what the
-- platform said is kept: whether a post is saved, or has an update waiting,
-- follows from posts and post_updates whenever the list is read.
CREATE TABLE post_lists (
    author_id INTEGER PRIMARY KEY REFERENCES authors(pk) ON DELETE CASCADE,
    fetched_at INTEGER NOT NULL
);
CREATE TABLE listed_posts (
    author_id INTEGER NOT NULL REFERENCES post_lists(author_id) ON DELETE CASCADE,
    remote_id TEXT NOT NULL,
    reason TEXT,
    title TEXT NOT NULL DEFAULT '',
    published_at INTEGER,
    source_url TEXT,
    plan TEXT,
    source_updated_at INTEGER,
    PRIMARY KEY(author_id, remote_id)
);

-- The version of a saved post that was last fetched from its platform. It waits
-- here until the reader applies or discards it. New originals (files) are in
-- the post's media folder already, but do not belong to the post before that.
CREATE TABLE post_updates (
    post_id INTEGER PRIMARY KEY REFERENCES posts(pk) ON DELETE CASCADE,
    id TEXT NOT NULL UNIQUE,
    fetched_at INTEGER NOT NULL,
    source_hash TEXT NOT NULL,
    content TEXT NOT NULL,
    files TEXT NOT NULL,
    documents TEXT NOT NULL
);

CREATE TABLE connections (
    platform_id INTEGER PRIMARY KEY REFERENCES platforms(pk) ON DELETE CASCADE,
    account TEXT NOT NULL,
    browser TEXT,
    session BLOB,
    invalid INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE account_authors (
    platform_id INTEGER NOT NULL REFERENCES connections(platform_id) ON DELETE CASCADE,
    remote_id TEXT NOT NULL,
    handle TEXT NOT NULL,
    name TEXT NOT NULL,
    profile TEXT,
    PRIMARY KEY(platform_id, remote_id)
);

CREATE TABLE index_entries (
    pk INTEGER PRIMARY KEY AUTOINCREMENT,
    post_id INTEGER NOT NULL REFERENCES posts(pk) ON DELETE CASCADE,
    file_id INTEGER REFERENCES files(pk) ON DELETE CASCADE,
    kind TEXT NOT NULL DEFAULT 'text' CHECK(kind IN ('text','image')),
    model TEXT NOT NULL,
    text_revision INTEGER NOT NULL,
    status TEXT NOT NULL,
    reason TEXT,
    updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX indexed_post ON index_entries(post_id) WHERE file_id IS NULL;
CREATE UNIQUE INDEX indexed_file ON index_entries(file_id,kind) WHERE file_id IS NOT NULL;
CREATE INDEX entries_by_post ON index_entries(post_id);

-- A picture or representative video frame uses -1. Each distinct note
-- timestamp adds one more searchable image and its display thumbnail.
CREATE TABLE image_sources (
    pk INTEGER PRIMARY KEY AUTOINCREMENT,
    file_id INTEGER NOT NULL REFERENCES files(pk) ON DELETE CASCADE,
    at_ms INTEGER NOT NULL DEFAULT -1,
    thumbnail BLOB,
    UNIQUE(file_id,at_ms),
    CHECK((at_ms=-1 AND thumbnail IS NULL) OR (at_ms>=0 AND length(thumbnail)>0 AND thumbnail IS NOT NULL))
);

CREATE TABLE text_chunks (
    pk INTEGER PRIMARY KEY AUTOINCREMENT,
    post_id INTEGER NOT NULL REFERENCES posts(pk) ON DELETE CASCADE,
    file_id INTEGER REFERENCES files(pk) ON DELETE CASCADE,
    field INTEGER NOT NULL,
    at_ms INTEGER,
    position INTEGER NOT NULL,
    text TEXT NOT NULL,
    hash TEXT NOT NULL
);
CREATE INDEX chunks_by_post ON text_chunks(post_id);
CREATE INDEX chunks_by_file ON text_chunks(file_id);

CREATE VIRTUAL TABLE fts_posts USING fts5(title, body, tokenize='trigram');
CREATE VIRTUAL TABLE fts_files USING fts5(name, text, notes, tokenize='trigram');

-- vec1 takes the dimension from the first inserted vector.
CREATE VIRTUAL TABLE vec_qwen3_06b_int8 USING vec1(vector,author_id,field);
CREATE VIRTUAL TABLE vec_qwen3_06b USING vec1(vector,author_id,field);
CREATE VIRTUAL TABLE vec_qwen3_4b_int8 USING vec1(vector,author_id,field);
CREATE VIRTUAL TABLE vec_qwen3_4b USING vec1(vector,author_id,field);
CREATE VIRTUAL TABLE vec_siglip2_224 USING vec1(vector,author_id,field);
CREATE VIRTUAL TABLE vec_siglip2_base USING vec1(vector,author_id,field);
CREATE VIRTUAL TABLE vec_siglip2_large USING vec1(vector,author_id,field);
CREATE VIRTUAL TABLE vec_fgclip2_base USING vec1(vector,author_id,field);
CREATE VIRTUAL TABLE vec_fgclip2_large USING vec1(vector,author_id,field);
CREATE VIRTUAL TABLE vec_fgclip2_so400m USING vec1(vector,author_id,field);

INSERT INTO vec_qwen3_06b_int8(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');
INSERT INTO vec_qwen3_06b(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');
INSERT INTO vec_qwen3_4b_int8(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');
INSERT INTO vec_qwen3_4b(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');
INSERT INTO vec_siglip2_224(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');
INSERT INTO vec_siglip2_base(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');
INSERT INTO vec_siglip2_large(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');
INSERT INTO vec_fgclip2_base(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');
INSERT INTO vec_fgclip2_large(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');
INSERT INTO vec_fgclip2_so400m(cmd,vector) VALUES('rebuild','{"index":"flat","distance":"cos"}');

CREATE TABLE view_prefs (scope TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE app_state (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE activity_days (
    day TEXT PRIMARY KEY,
    seconds INTEGER NOT NULL DEFAULT 0,
    views INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE snapshots (
    pk INTEGER PRIMARY KEY,
    id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    source TEXT NOT NULL,
    commit_hash TEXT NOT NULL,
    hidden INTEGER NOT NULL DEFAULT 0,
    authors INTEGER NOT NULL,
    posts INTEGER NOT NULL,
    changes TEXT NOT NULL,
    previews TEXT NOT NULL
);
-- Snapshot metadata must survive deletion of the live library objects.
CREATE TABLE snapshot_baseline (
    kind TEXT NOT NULL,
    id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    digest TEXT NOT NULL,
    detail TEXT NOT NULL,
    PRIMARY KEY(kind, id)
);
CREATE TABLE snapshot_objects (file_id TEXT PRIMARY KEY, object_hash TEXT NOT NULL);

CREATE TABLE mcp_keys (
    pk INTEGER PRIMARY KEY,
    id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    digest BLOB NOT NULL UNIQUE,
    suffix TEXT NOT NULL,
    permissions TEXT NOT NULL,
    all_authors INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    last_used_at INTEGER
);
CREATE TABLE mcp_key_authors (
    key_id INTEGER NOT NULL REFERENCES mcp_keys(pk) ON DELETE CASCADE,
    author_id INTEGER NOT NULL REFERENCES authors(pk) ON DELETE CASCADE,
    PRIMARY KEY(key_id, author_id)
);
CREATE INDEX mcp_by_author ON mcp_key_authors(author_id);
-- Cover manual additions, platform imports and newly restored authors alike.
CREATE TRIGGER grant_new_author AFTER INSERT ON authors BEGIN
    INSERT INTO mcp_key_authors(key_id,author_id)
        SELECT pk,new.pk FROM mcp_keys WHERE all_authors=1;
END;

-- Virtual tables cannot declare foreign keys. These triggers also fire for
-- cascades from a parent author or platform.
CREATE TRIGGER unindex_post AFTER DELETE ON posts BEGIN
    DELETE FROM fts_posts WHERE rowid = OLD.pk;
END;
CREATE TRIGGER unindex_file AFTER DELETE ON files BEGIN
    DELETE FROM fts_files WHERE rowid = OLD.pk;
END;
CREATE TRIGGER unindex_image AFTER DELETE ON image_sources BEGIN
    DELETE FROM vec_siglip2_224 WHERE rowid = OLD.pk;
    DELETE FROM vec_siglip2_base WHERE rowid = OLD.pk;
    DELETE FROM vec_siglip2_large WHERE rowid = OLD.pk;
    DELETE FROM vec_fgclip2_base WHERE rowid = OLD.pk;
    DELETE FROM vec_fgclip2_large WHERE rowid = OLD.pk;
    DELETE FROM vec_fgclip2_so400m WHERE rowid = OLD.pk;
END;
CREATE TRIGGER unindex_chunk AFTER DELETE ON text_chunks BEGIN
    DELETE FROM vec_qwen3_06b_int8 WHERE rowid = OLD.pk;
    DELETE FROM vec_qwen3_06b WHERE rowid = OLD.pk;
    DELETE FROM vec_qwen3_4b_int8 WHERE rowid = OLD.pk;
    DELETE FROM vec_qwen3_4b WHERE rowid = OLD.pk;
END;

-- A remote link can be external, present, or previously archived but deleted.
CREATE TRIGGER remember_target AFTER DELETE ON posts
WHEN OLD.remote_id IS NOT NULL AND EXISTS(SELECT 1 FROM authors WHERE pk=OLD.author_id) BEGIN
    INSERT OR IGNORE INTO app_state(key,value) VALUES('removed:'||OLD.author_id||':'||OLD.remote_id,'1');
END;
CREATE TRIGGER restore_target AFTER INSERT ON posts WHEN NEW.remote_id IS NOT NULL BEGIN
    DELETE FROM app_state WHERE key='removed:'||NEW.author_id||':'||NEW.remote_id;
END;
CREATE TRIGGER forget_targets AFTER DELETE ON authors BEGIN
    DELETE FROM app_state WHERE key GLOB ('removed:'||OLD.pk||':*');
END;
