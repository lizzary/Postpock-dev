package exporting

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Key struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Kind   string  `json:"kind"`
	Values []Value `json:"values"`
}

type Value struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type field struct{ id, kind, zh, en string }

var builtins = []field{
	{"authorName", "both", "作者名", "Author name"},
	{"authorId", "both", "作者 ID", "Author ID"},
	{"postTitle", "both", "投稿标题", "Post title"},
	{"postId", "both", "投稿 ID", "Post ID"},
	{"role", "both", "资源类型", "Resource type"},
	{"extension", "both", "文件扩展名", "File extension"},
	{"publishedYear", "both", "发布年", "Publication year"},
	{"publishedMonth", "both", "发布月", "Publication month"},
	{"publishedDay", "both", "发布日", "Publication day"},
	{"publishedYearMonth", "aggregate", "发布年月", "Publication year and month"},
	{"publishedMonthDay", "aggregate", "发布月日", "Publication month and day"},
	{"publishedDate", "both", "发布日期", "Publication date"},
	{"archivedYear", "aggregate", "归档年", "Archive year"},
	{"archivedMonth", "aggregate", "归档月", "Archive month"},
	{"archivedDay", "aggregate", "归档日", "Archive day"},
	{"archivedYearMonth", "aggregate", "归档年月", "Archive year and month"},
	{"archivedMonthDay", "aggregate", "归档月日", "Archive month and day"},
	{"archivedDate", "both", "归档日期", "Archive date"},
	{"name", "data", "原文件名", "Original name"},
	{"size", "data", "文件大小（字节）", "Size in bytes"},
	{"width", "data", "图片宽度", "Image width"},
	{"height", "data", "图片高度", "Image height"},
	{"position", "data", "投稿内序号", "Position in post"},
	{"imagePosition", "data", "图片序号", "Image number"},
	{"exportPosition", "data", "导出序号", "Export number"},
	{"exportDate", "data", "导出日期", "Export date"},
	{"exportTime", "data", "导出时间", "Export time"},
}

func roleLabel(role, lang string) string {
	if lang == "en" {
		return map[string]string{"image": "Body image", "video": "Video", "audio": "Audio", "attachment": "Attachment", "cover": "Cover", "post": "Post"}[role]
	}
	return map[string]string{"image": "正文图片", "video": "视频", "audio": "音频", "attachment": "附件", "cover": "封面", "post": "文章"}[role]
}

func standardKeys(lang, mode string) []Key {
	keys := make([]Key, 0, len(builtins))
	for _, f := range builtins {
		label := f.zh
		if lang == "en" {
			label = f.en
		}
		k := Key{f.id, label, f.kind, []Value{}}
		if f.id == "role" {
			roles := []string{"cover", "image", "attachment", "audio", "video"}
			if mode == ModePosts {
				roles = []string{"post"}
			}
			for _, role := range roles {
				k.Values = append(k.Values, Value{role, roleLabel(role, lang)})
			}
		}
		keys = append(keys, k)
	}
	return keys
}

const customPrefix = "custom:"

// Builtins share an ID despite customized display names. User platforms
// correspond by name. Never mix local integer platform or post keys.
func (c *catalog) merge(other catalog) {
	if other.reason != nil && *other.reason == "noAuthors" {
		return
	}
	if c.reason != nil && *c.reason == "noAuthors" {
		*c = other
		return
	}
	if c.reason != nil || other.reason != nil || c.platform != other.platform {
		c.reason = new("mixedPlatforms")
		c.keys = c.keys[:len(builtins)]
		return
	}
	for _, key := range other.keys[len(builtins):] {
		i := slices.IndexFunc(c.keys, func(k Key) bool { return key.ID == k.ID })
		if i < 0 {
			c.keys = append(c.keys, key)
			continue
		}
		target := &c.keys[i]
		if target.Label == strings.TrimPrefix(key.ID, customPrefix) {
			target.Label = key.Label
		}
		target.Values = append(target.Values, key.Values...)
		slices.SortStableFunc(target.Values, func(a, b Value) int {
			if a.ID == b.ID {
				return cmp.Compare(labelRank(a), labelRank(b))
			}
			return cmp.Compare(a.ID, b.ID)
		})
		target.Values = slices.CompactFunc(target.Values, func(a, b Value) bool { return a.ID == b.ID })
	}
	slices.SortFunc(c.keys[len(builtins):], func(a, b Key) int { return cmp.Compare(a.ID, b.ID) })
}

// Prefer translated labels when only one library has a translation.
func labelRank(v Value) int {
	if v.ID == v.Label {
		return 1
	}
	return 0
}

// Labels belong to the connector's platform, even when the post carrying
// the translation isn't in this particular export.
type translations struct {
	Key   map[string]string `json:"key"`
	Value map[string]string `json:"value"`
}

type catalog struct {
	platform string
	keys     []Key
	reason   *string
	values   map[int64]map[string]string
}

func (c *catalog) load(ctx context.Context, tx *sql.Tx, platform int64, lang string, retainValues bool, scope []string) error {
	query := `SELECT k.key,k.kind,k.value,k.labels,k.post_id
        FROM post_keys k JOIN posts p ON p.pk=k.post_id JOIN authors a ON a.pk=p.author_id
        WHERE a.platform_id=?`
	args := []any{platform}
	if scope != nil {
		query += " AND " + selectedAuthors
		args = append(args, jsonList(scope))
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY k.key,k.value,k.post_id", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if retainValues {
		c.values = make(map[int64]map[string]string)
	}
	var key *Key
	var value *Value
	for rows.Next() {
		var id, kind, v string
		var labels []byte
		var pk int64
		if err := rows.Scan(&id, &kind, &v, &labels, &pk); err != nil {
			return err
		}
		var names translations
		if len(labels) > 0 {
			if err := json.Unmarshal(labels, &names); err != nil {
				return fmt.Errorf("read labels for %q: %w", id, err)
			}
		}
		if key == nil || key.ID != customPrefix+id {
			c.keys = append(c.keys, Key{ID: customPrefix + id, Label: id, Kind: kind})
			key = &c.keys[len(c.keys)-1]
			value = nil
		}
		if value == nil || value.ID != v {
			key.Values = append(key.Values, Value{ID: v, Label: v})
			value = &key.Values[len(key.Values)-1]
		}
		if names.Key[lang] != "" {
			key.Label = names.Key[lang]
		}
		if names.Value[lang] != "" {
			value.Label = names.Value[lang]
		}
		if retainValues {
			if c.values[pk] == nil {
				c.values[pk] = make(map[string]string)
			}
			c.values[pk][key.ID] = v
		}
	}
	return rows.Err()
}

// Translate once the full catalog is known. A label supplied by one
// selected library must apply to the same value in every other one.
func (sel selection) translate(ctx context.Context, keys []Key) error {
	names := make(map[string]map[string]string)
	for _, k := range keys {
		for _, v := range k.Values {
			if names[k.ID] == nil {
				names[k.ID] = make(map[string]string)
			}
			names[k.ID][v.ID] = v.Label
		}
	}
	for _, p := range sel {
		for _, post := range p.keys.values {
			if err := ctx.Err(); err != nil {
				return err
			}
			for k, v := range post {
				post[k] = names[k][v]
			}
		}
	}
	return nil
}

type file struct {
	authorName, authorID, postTitle, postID                string
	name, extension, role, kind                            string
	published, archived, exported                          time.Time
	position, imagePosition, exportPosition, width, height int
	size                                                   int64
	custom                                                 map[string]string
}

func (f *file) value(key, lang string) string {
	switch key {
	case "authorName":
		return f.authorName
	case "authorId":
		return f.authorID
	case "postTitle":
		return f.postTitle
	case "postId":
		return f.postID
	case "role":
		return roleLabel(f.role, lang)
	case "name":
		return f.name
	case "extension":
		return f.extension
	case "size":
		return strconv.FormatInt(f.size, 10)
	case "width":
		if f.kind == "image" && f.width > 0 {
			return strconv.Itoa(f.width)
		}
	case "height":
		if f.kind == "image" && f.height > 0 {
			return strconv.Itoa(f.height)
		}
	case "position":
		return fmt.Sprintf("%03d", f.position)
	case "imagePosition":
		if f.imagePosition > 0 {
			return fmt.Sprintf("%03d", f.imagePosition)
		}
	case "exportPosition":
		return fmt.Sprintf("%03d", f.exportPosition)
	case "exportDate":
		return date(f.exported, "Date", lang)
	case "exportTime":
		return date(f.exported, "Date", lang) + f.exported.Format("_15-04-05")
	default:
		if code, ok := strings.CutPrefix(key, "published"); ok {
			return date(f.published, code, lang)
		}
		if code, ok := strings.CutPrefix(key, "archived"); ok {
			return date(f.archived, code, lang)
		}
		return f.custom[key]
	}
	return ""
}

func date(t time.Time, code, lang string) string {
	if lang == "en" {
		return t.Format(map[string]string{"Year": "2006", "Month": "01", "Day": "02", "YearMonth": "2006-01", "MonthDay": "01-02", "Date": time.DateOnly}[code])
	}
	return t.Format(map[string]string{"Year": "2006年", "Month": "01月", "Day": "02日", "YearMonth": "2006年01月", "MonthDay": "01月02日", "Date": "2006年01月02日"}[code])
}
