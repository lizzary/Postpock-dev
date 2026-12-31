package search

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"postpock/internal/content"
	"postpock/internal/library"
	"postpock/internal/store"
)

type MediaQuery struct {
	PlatformIDs []string `json:"platformIds"`
	AuthorIDs   []string `json:"authorIds"`
	PostID      string   `json:"postId"`
	Kind        string   `json:"kind"`
	Noted       bool     `json:"noted"`
	Unindexed   bool     `json:"unindexed"`
	Text        string   `json:"text"`
	Fuzzy       bool     `json:"fuzzy"`
	PictureID   string   `json:"pictureId"`
	Fields      []string `json:"fields"`
	Sort        string   `json:"sort"`
	Order       string   `json:"order"`
	Seed        int64    `json:"seed"`

	TextModel, ImageModel string       `json:"-"`
	Meaning, Picture      store.Vector `json:"-"`
}

type MediaGroup struct {
	AuthorID string `json:"authorId,omitempty"`
	Month    string `json:"month,omitempty"`
	Start    int    `json:"start"`
	Count    int    `json:"count"`
}

type MediaPart struct {
	library.MediaOwner
	Count     int    `json:"count"`
	PreviewID string `json:"previewId,omitempty"`
}

func (p *MediaPart) include(f mediaRow) {
	p.Count++
	if p.PreviewID == "" && f.preview {
		p.PreviewID = f.id
	}
}

type MediaAuthor struct {
	MediaPart
	PlatformID string `json:"platformId"`
	DatabaseID string `json:"databaseId,omitempty"`
}

type MediaResult struct {
	Frames             map[string]VideoFrame `json:"frames,omitempty"`
	IDs                []string              `json:"ids"`
	PostStarts         map[string]int        `json:"postStarts"`
	ContinuedAt        []int                 `json:"continuedAt,omitempty"`
	Groups             []MediaGroup          `json:"groups"`
	Counts             map[string]int        `json:"counts"`
	Platforms          []MediaPart           `json:"platforms"`
	Authors            []MediaAuthor         `json:"authors"`
	SimilarCount       int                   `json:"similarCount"`
	HasIndexedPictures bool                  `json:"hasIndexedPictures"`
}

func (q MediaQuery) Validate() error {
	switch q.Sort {
	case "", "library", "random", "publishedAt", "archivedAt", "size":
	default:
		return library.InvalidField("sort")
	}
	if q.Order != "" && q.Order != "asc" && q.Order != "desc" {
		return library.InvalidField("order")
	}
	switch q.Kind {
	case "", "image", "video", "audio":
	default:
		return library.InvalidField("kind")
	}
	for _, field := range q.Fields {
		switch field {
		case "title", "author", "name", "notes":
		default:
			return library.InvalidField("fields")
		}
	}
	for _, id := range q.PlatformIDs {
		if strings.TrimSpace(id) == "" {
			return library.InvalidField("platformIds")
		}
	}
	for _, id := range q.AuthorIDs {
		if strings.TrimSpace(id) == "" {
			return library.InvalidField("authorIds")
		}
	}
	if strings.ContainsRune(q.Text, 0) {
		return library.InvalidField("text")
	}
	if q.PictureID != "" && strings.TrimSpace(q.PictureID) == "" {
		return library.InvalidField("pictureId")
	}
	return nil
}

type mediaOrder struct {
	author   MediaAuthor
	platform MediaPart
	rank     int
	sort     string
	asc      bool
}

// Read page preferences once per author. A missing or unrecognized preference
// falls back to the article list's default, newest publication first.
func mediaOrderByAuthor(ctx context.Context, tx *sql.Tx, merged bool) (map[int64]*mediaOrder, error) {
	query := `SELECT a.pk,a.id,a.name,l.id,l.name,coalesce(json_extract(v.value,'$.sort'),''),
            coalesce(json_extract(v.value,'$.order')='asc',0)
        FROM authors a JOIN platforms l ON l.pk=a.platform_id
        LEFT JOIN view_prefs v ON v.scope='author:'||a.id`
	// The joint home order already accounts for all authors. Attached
	// libraries contribute only each author's local article preferences.
	if !merged {
		query = `WITH home AS MATERIALIZED (
          SELECT value,coalesce(json_extract(value,'$.sort'),'custom') AS sort FROM view_prefs WHERE scope='home'
        ), ordering AS MATERIALIZED (
          SELECT value,key FROM json_each((SELECT value FROM home WHERE sort='custom'),'$.authorOrder')
        )
        ` + query + `
        LEFT JOIN home h ON true
        LEFT JOIN ordering o ON o.value=a.id
        ORDER BY l.position,o.key NULLS LAST,
            CASE WHEN h.sort='name' THEN a.name END COLLATE NOCASE,
            CASE h.sort WHEN 'posts' THEN ` + library.AuthorPostCountSQL + `
                WHEN 'name' THEN NULL ELSE ` + library.AuthorLatestSQL + ` END DESC,
            ` + library.AuthorPositionSQL
	}
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orders := map[int64]*mediaOrder{}
	for rows.Next() {
		var pk int64
		m := &mediaOrder{rank: len(orders)}
		if err := rows.Scan(&pk, &m.author.ID, &m.author.Name, &m.platform.ID, &m.platform.Name, &m.sort, &m.asc); err != nil {
			return nil, err
		}
		m.author.PlatformID = m.platform.ID
		orders[pk] = m
	}
	return orders, rows.Err()
}

type mediaRow struct {
	video                     bool
	atMS                      *int64
	id, post, titleKey        string
	position                  int
	size, published, archived int64
	owner                     *mediaOrder
	score                     float32
	fuzzyOnly                 bool
	preview                   bool
}

func (q MediaQuery) compare(a, b mediaRow) int {
	asc := q.Order == "asc"
	var c int
	switch q.Sort {
	case "size":
		c = cmp.Compare(a.size, b.size)
	case "publishedAt":
		c = cmp.Compare(a.published, b.published)
	case "archivedAt":
		c = cmp.Compare(a.archived, b.archived)
	default:
		if a.owner != b.owner {
			return cmp.Or(cmp.Compare(a.owner.rank, b.owner.rank), cmp.Compare(a.owner.author.ID, b.owner.author.ID),
				cmp.Compare(a.owner.author.DatabaseID, b.owner.author.DatabaseID))
		}
		asc = a.owner.asc
		switch a.owner.sort {
		case "title":
			c = cmp.Compare(a.titleKey, b.titleKey)
		case "archivedAt":
			c = cmp.Compare(a.archived, b.archived)
		default:
			c = cmp.Compare(a.published, b.published)
		}
	}
	if c == 0 {
		c = cmp.Compare(a.post, b.post)
	}
	if c == 0 {
		return cmp.Or(cmp.Compare(a.position, b.position), cmp.Compare(a.id, b.id))
	}
	if asc {
		return c
	}
	return -c
}

func (q MediaQuery) Run(ctx context.Context, lib *library.Service) (MediaResult, error) {
	return q.RunAll(ctx, library.Collection{lib})
}

// Vector indexes and row numbers are local. Accumulate eligible files
// before ranking, limiting and computing article offsets across libraries.
func (q MediaQuery) RunAll(ctx context.Context, libs library.Collection) (MediaResult, error) {
	var platforms *library.PlatformMap
	var ranks map[string]int
	var err error
	if len(libs) > 1 {
		platforms, err = libs.VisiblePlatforms(ctx)
		if err != nil {
			return MediaResult{}, err
		}
		if q.Sort == "" || q.Sort == "library" {
			home, err := libs.Home(ctx)
			if err != nil {
				return MediaResult{}, err
			}
			ranks = home.AuthorRanks()
		}
	}
	var files []mediaRow
	result := MediaResult{Counts: map[string]int{"image": 0, "video": 0, "audio": 0}}
	for _, lib := range libs {
		local := q
		if platforms != nil && len(q.PlatformIDs) > 0 {
			local.PlatformIDs = platforms.LocalIDs(lib.DatabaseID(), q.PlatformIDs)
			if len(local.PlatformIDs) == 0 && len(q.AuthorIDs) == 0 {
				continue
			}
		}
		files, err = local.readMedia(ctx, lib, platforms, ranks, &result, files)
		if err != nil {
			return MediaResult{}, err
		}
	}
	return q.sorted(ctx, files, result)
}

func (q MediaQuery) readMedia(ctx context.Context, lib *library.Service, platforms *library.PlatformMap, ranks map[string]int, result *MediaResult, files []mediaRow) ([]mediaRow, error) {
	terms := splitTerms(q.Text)
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		owners, err := mediaOrderByAuthor(ctx, tx, platforms != nil)
		if err != nil {
			return err
		}
		if platforms != nil {
			for _, owner := range owners {
				owner.author.DatabaseID = lib.DatabaseID()
				platforms.PresentMedia(&owner.platform.MediaOwner)
				owner.author.PlatformID = owner.platform.ID
				if rank, ok := ranks[owner.author.ID]; ok {
					owner.rank = rank
				} else {
					owner.rank = len(ranks)
				}
			}
		}
		scores, err := q.mediaScores(ctx, tx, owners)
		if err != nil {
			return err
		}
		rows, err := q.rows(ctx, tx, len(terms) > 0)
		if err != nil {
			return err
		}
		defer rows.Close()
		var row mediaRow
		var author, pk, postPK int64
		var attachment, indexed bool
		var kind, title, name, notes string
		fields := []any{&row.id, &kind, &row.size, &row.position, &row.post, &row.published, &row.archived, &author, &row.titleKey}
		if scores != nil {
			fields = append(fields, &pk, &postPK, &attachment)
		}
		if q.Picture.Model != "" {
			fields = append(fields, &indexed)
		}
		if len(terms) > 0 {
			fields = append(fields, &title, &name, &notes)
		}
		for rows.Next() {
			if err := rows.Scan(fields...); err != nil {
				return err
			}
			row.owner = owners[author]
			row.preview = kind != "audio"
			selected := q.Kind == "" || q.Kind == kind
			if indexed && selected && (kind == "image" || kind == "video") {
				result.HasIndexedPictures = true
			}
			row.fuzzyOnly = len(terms) > 0 && !q.matches(terms, title, row.owner.author.Name, name, notes)
			if row.fuzzyOnly {
				if scores == nil {
					continue
				}
				row.score = max(scores.posts[postPK], scores.notes[pk])
				if attachment {
					row.score = max(row.score, scores.names[pk])
				}
				if row.score == 0 {
					continue
				}
			}
			if q.Picture.Model != "" {
				best, ok := scores.pictures[pk]
				if !ok || kind != "image" && kind != "video" {
					continue
				}
				row.video, row.score, row.atMS = kind == "video", best.score, best.atMS
				if selected {
					result.HasIndexedPictures = true
				}
			}
			result.Counts[kind]++
			if selected {
				files = append(files, row)
			}
		}
		return rows.Err()
	})
	return files, err
}

func (q MediaQuery) sorted(ctx context.Context, files []mediaRow, result MediaResult) (MediaResult, error) {
	if q.Sort == "random" {
		rand.New(rand.NewPCG(uint64(q.Seed), 0)).Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
	} else {
		slices.SortFunc(files, q.compare)
	}
	if q.Picture.Model != "" {
		slices.SortStableFunc(files, func(a, b mediaRow) int { return cmp.Compare(b.score, a.score) })
		files = files[:min(240, len(files))]
		// Counts describe the available results for each kind before the
		// kind filter, even when only one kind is currently selected.
		for kind, count := range result.Counts {
			result.Counts[kind] = min(240, count)
		}
	} else if q.Meaning.Model != "" {
		// Preserve the chosen library order among literal matches and ties.
		slices.SortStableFunc(files, func(a, b mediaRow) int {
			if a.fuzzyOnly != b.fuzzyOnly {
				if a.fuzzyOnly {
					return 1
				}
				return -1
			}
			if a.fuzzyOnly {
				return cmp.Compare(b.score, a.score)
			}
			return 0
		})
	}
	if err := ctx.Err(); err != nil {
		return MediaResult{}, err
	}
	result.collect(files, q.Sort)
	return result, nil
}

func (q MediaQuery) rows(ctx context.Context, tx *sql.Tx, text bool) (*sql.Rows, error) {
	var args []any
	query := `SELECT f.id,f.kind,f.size,coalesce(f.position,0),p.id,p.published_at,p.archived_at,p.author_id,p.title_key`
	if q.Meaning.Model != "" || q.Picture.Model != "" {
		query += ",f.pk,p.pk,f.role='attachment'"
	}
	if q.Picture.Model != "" {
		// The vector search itself omits pictures below the similarity threshold.
		query += ",EXISTS(SELECT 1 FROM index_entries WHERE file_id=f.pk AND kind='image' AND model=? AND status='indexed')"
		args = append(args, q.Picture.Model)
	}
	if text {
		query += `,p.title||' '||p.subtitle,f.name||CASE WHEN f.extension='' THEN '' ELSE '.'||f.extension END`
		if len(q.Fields) == 0 || slices.Contains(q.Fields, "notes") {
			query += ",iif(" + notedFileSQL + ",(SELECT notes FROM fts_files WHERE rowid=f.pk),'')"
		} else {
			query += ",''"
		}
	}
	query += " FROM files f JOIN posts p ON p.pk=f.post_id WHERE " + library.MediaFileSQL
	if len(q.AuthorIDs)+len(q.PlatformIDs) > 0 {
		authors, err := json.Marshal(q.AuthorIDs)
		if err != nil {
			return nil, err
		}
		platforms, err := json.Marshal(q.PlatformIDs)
		if err != nil {
			return nil, err
		}
		query += ` AND p.author_id IN (SELECT a.pk FROM authors a JOIN platforms l ON l.pk=a.platform_id
             WHERE a.id IN (SELECT value FROM json_each(?)) OR l.id IN (SELECT value FROM json_each(?)))`
		args = append(args, string(authors), string(platforms))
	}
	if q.PostID != "" {
		query += " AND p.id=?"
		args = append(args, q.PostID)
	}
	if q.Noted {
		query += " AND EXISTS (SELECT 1 FROM notes WHERE file_id=f.pk)"
	}
	if q.Unindexed {
		// A completed text entry cannot hide a missing video frame, or vice versa.
		var missing []string
		if q.ImageModel != "" {
			missing = append(missing, `(f.kind IN ('image','video') AND NOT EXISTS (
				SELECT 1 FROM index_entries e WHERE e.file_id=f.pk AND e.kind='image'
				AND e.status='indexed' AND e.model=? AND e.text_revision=iif(f.kind='video',f.note_revision,1)))`)
			args = append(args, q.ImageModel)
		} else {
			missing = append(missing, `(f.kind='image' AND NOT `+library.HasNoteTextSQL+` AND NOT EXISTS (
				SELECT 1 FROM index_entries WHERE file_id=f.pk AND kind='image' AND status='indexed'))`)
		}
		if q.TextModel != "" {
			missing = append(missing, "("+library.HasNoteTextSQL+` AND NOT EXISTS (
				SELECT 1 FROM index_entries e WHERE e.file_id=f.pk AND e.kind='text'
				AND e.status='indexed' AND e.model=? AND e.text_revision=f.note_revision))`)
			args = append(args, q.TextModel)
		} else if q.ImageModel == "" {
			missing = append(missing, "("+library.HasNoteTextSQL+" AND NOT EXISTS (SELECT 1 FROM index_entries WHERE file_id=f.pk AND kind='text' AND status='indexed' AND text_revision=f.note_revision))")
		}
		query += " AND (" + strings.Join(missing, " OR ") + ")"
	}
	if q.Sort == "random" {
		query += " ORDER BY f.pk"
	}
	return tx.QueryContext(ctx, query, args...)
}

func (q MediaQuery) matches(terms []string, title, author, name, notes string) bool {
	values := [...]string{title, author, name, notes}
	for i, key := range [...]string{"title", "author", "name", "notes"} {
		if len(q.Fields) != 0 && !slices.Contains(q.Fields, key) {
			values[i] = ""
		} else if key != "notes" {
			values[i] = content.Normalize(values[i])
		}
	}
	for _, term := range terms {
		if !slices.ContainsFunc(values[:], func(value string) bool { return strings.Contains(value, term) }) {
			return false
		}
	}
	return true
}

func (r *MediaResult) collect(files []mediaRow, order string) {
	r.IDs = make([]string, len(files))
	r.PostStarts = map[string]int{}
	r.Groups = []MediaGroup{}
	r.Authors = []MediaAuthor{}
	r.Platforms = []MediaPart{}
	authors, platforms := map[string]int{}, map[string]int{}
	for i, f := range files {
		r.IDs[i] = f.id
		if f.video {
			if r.Frames == nil {
				r.Frames = make(map[string]VideoFrame)
			}
			r.Frames[f.id] = videoFrame(f.owner.author.DatabaseID, f.id, f.atMS)
		}
		if f.fuzzyOnly {
			r.SimilarCount++
		}
		if _, ok := r.PostStarts[f.post]; !ok {
			r.PostStarts[f.post] = i
		} else if files[i-1].post != f.post {
			// Size, random and relevance order may split one article into multiple runs.
			r.ContinuedAt = append(r.ContinuedAt, i)
		}
		a, p := f.owner.author, f.owner.platform
		if _, ok := authors[a.ID]; !ok {
			authors[a.ID] = len(r.Authors)
			r.Authors = append(r.Authors, a)
		}
		r.Authors[authors[a.ID]].include(f)
		if _, ok := platforms[p.ID]; !ok {
			platforms[p.ID] = len(r.Platforms)
			r.Platforms = append(r.Platforms, p)
		}
		r.Platforms[platforms[p.ID]].include(f)
		group := MediaGroup{Start: i}
		switch order {
		case "", "library":
			group.AuthorID = a.ID
		case "publishedAt":
			group.Month = time.UnixMilli(f.published).Format("2006-01")
		case "archivedAt":
			group.Month = time.UnixMilli(f.archived).Format("2006-01")
		default:
			continue
		}
		n := len(r.Groups)
		if n == 0 || r.Groups[n-1].AuthorID != group.AuthorID || r.Groups[n-1].Month != group.Month {
			r.Groups = append(r.Groups, group)
		}
		r.Groups[len(r.Groups)-1].Count++
	}
}

type MediaPick struct {
	ID         string `json:"id"`
	PostID     string `json:"postId"`
	AuthorID   string `json:"authorId"`
	DatabaseID string `json:"databaseId,omitempty"`
}

// Select one image uniformly within each post before sampling the posts.
// An illustration set therefore has the same chance as a single picture.
func MediaPicks(ctx context.Context, lib *library.Service, seed int64, limit int) ([]MediaPick, error) {
	return MediaPicksAll(ctx, library.Collection{lib}, seed, limit)
}

func MediaPicksAll(ctx context.Context, libs library.Collection, seed int64, limit int) ([]MediaPick, error) {
	if limit == 0 {
		limit = 6
	}
	if limit < 1 || limit > 200 {
		return nil, library.InvalidField("limit")
	}
	random := rand.New(rand.NewPCG(uint64(seed), 0))
	picks := []MediaPick{}
	for _, lib := range libs {
		var err error
		picks, err = samplePosts(ctx, lib, random, picks)
		if err != nil {
			return nil, err
		}
	}
	random.Shuffle(len(picks), func(i, j int) { picks[i], picks[j] = picks[j], picks[i] })
	return picks[:min(limit, len(picks))], nil
}

func samplePosts(ctx context.Context, lib *library.Service, random *rand.Rand, picks []MediaPick) ([]MediaPick, error) {
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT f.id,p.id,a.id FROM files f
            JOIN posts p ON p.pk=f.post_id JOIN authors a ON a.pk=p.author_id
            WHERE f.kind='image' AND `+library.MediaFileSQL+" ORDER BY f.post_id,f.pk")
		if err != nil {
			return err
		}
		defer rows.Close()
		pick := MediaPick{DatabaseID: lib.DatabaseID()}
		count := 0
		for rows.Next() {
			if err := rows.Scan(&pick.ID, &pick.PostID, &pick.AuthorID); err != nil {
				return err
			}
			last := len(picks) - 1
			if count == 0 || picks[last].PostID != pick.PostID {
				picks = append(picks, pick)
				count = 1
			} else {
				count++
				if random.IntN(count) == 0 {
					picks[last] = pick
				}
			}
		}
		return rows.Err()
	})
	return picks, err
}
