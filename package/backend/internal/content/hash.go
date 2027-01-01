package content

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strconv"

	"github.com/kalafut/imohash"
)

// Original 只包含可以编辑且参与原版比较的字段。Body 是 Encode 返回的规范 JSON，
// 时间一律为 UTC 毫秒。文件在源草稿中使用来源标识，在本地原版中使用本地 ID。
type Original struct {
	Title       string
	Subtitle    string
	PublishedAt int64
	CoverID     string
	Body        string
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Fingerprint 分项保存摘要，使改回原样的字段能独立恢复。存档时间和备注不属于原版。
func (o Original) Fingerprint() string {
	data, _ := json.Marshal(map[string]string{
		"title":       digest(o.Title),
		"subtitle":    digest(o.Subtitle),
		"publishedAt": digest(strconv.FormatInt(o.PublishedAt, 10)),
		"coverId":     digest(o.CoverID),
		"body":        digest(o.Body),
	})
	return string(data)
}

// ChangedFrom names the fields that differ from a saved fingerprint.
func (o Original) ChangedFrom(fingerprint string) ([]string, error) {
	var old, now map[string]string
	if err := json.Unmarshal([]byte(fingerprint), &old); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(o.Fingerprint()), &now); err != nil {
		return nil, err
	}
	fields := []string{}
	for _, name := range []string{"title", "subtitle", "publishedAt", "coverId", "body"} {
		if old[name] != now[name] {
			fields = append(fields, name)
		}
	}
	return fields, nil
}

type SourceFile struct {
	SourceID string
	Name     string
	Size     int64
}

// SourceHash 接收稳定字段的白名单。文件按文中顺序排列，自定义键按 ID 排序；
// 临时下载 URL、采集时间等易变字段不进入输入。
func (o Original) SourceHash(groups, data map[string]string, files []SourceFile) string {
	source := struct {
		Original
		Groups map[string]string `json:",omitempty"`
		Data   map[string]string `json:",omitempty"`
		Files  []SourceFile      `json:",omitempty"`
	}{o, groups, data, files}
	encoded, _ := json.Marshal(source)
	return digest(string(encoded))
}

// SampleHash 只能筛选可能相同的文件，不能证明两者相同。
func SampleHash(r io.ReaderAt, size int64) (string, error) {
	// imohash 按 size < threshold 判断是否读取全部字节，恰好 1 MiB 也需全读。
	h := imohash.NewCustom(64<<10, (1<<20)+1)
	sum, err := h.SumSectionReader(io.NewSectionReader(r, 0, size))
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(sum[:]), nil
}
