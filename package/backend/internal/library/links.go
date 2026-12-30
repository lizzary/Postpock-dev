package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"postpock/internal/connector"
	"postpock/internal/content"
)

// Record the remote identity before serializing and fingerprinting the body.
// Keep the original URL, even if the destination is already in the library.
func platformLink(link *content.Link) *content.Link {
	if link == nil || link.PostID != "" || link.PlatformID != "" || link.RemoteID != "" {
		return link
	}
	platform, id, ok := connector.IdentifyPost(link.URL)
	if !ok {
		return link
	}
	return &content.Link{URL: link.URL, PlatformID: platform, RemoteID: id}
}

func withPlatformLinks(src content.Body) content.Body {
	body := slices.Clone(src)
	for i := range body {
		block := &body[i]
		block.Link = platformLink(block.Link)
		block.Runs = slices.Clone(block.Runs)
		for j := range block.Runs {
			block.Runs[j].Link = platformLink(block.Runs[j].Link)
		}
		if len(block.Children) > 0 {
			block.Children = withPlatformLinks(block.Children)
		}
	}
	return body
}

// Links 与正文中出现的链接一一对应。派生信息不写回正文，否则目标文章改名
// 会使引用它的文章产生本地修改，编辑保存还会丢掉原始的远端标识。
type ResolvedLink struct {
	DatabaseID  string  `json:"databaseId,omitempty"`
	Kind        string  `json:"kind"`
	URL         *string `json:"url"`
	PostID      *string `json:"postId"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	CoverID     *string `json:"coverId"`
}

// 链接卡可能需要提取其他文章的正文摘要。提前在只读事务中组装，
// 避免占用写连接，也避免提交后读失败让调用者误以为保存失败。
func (s *Service) prepareLinks(ctx context.Context, p *postRow) error {
	links := p.Body.Links()
	if len(links) == 0 {
		p.Links = []ResolvedLink{}
		return nil
	}
	return s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		p.Links, err = p.resolveLinks(ctx, tx, links)
		return err
	})
}

func excerpt(blocks content.Body) *string {
	text := strings.Join(strings.Fields(blocks.Text()), " ")
	n := 0
	for pos := range text {
		if n == 140 {
			return new(text[:pos] + "…")
		}
		n++
	}
	return optionalText(text)
}

func (p *postRow) resolveLinks(ctx context.Context, tx *sql.Tx, links []content.Link) ([]ResolvedLink, error) {
	result := make([]ResolvedLink, len(links))
	var targets []content.Link
	positions := make(map[content.Link][]int)
	for i, l := range links {
		result[i] = ResolvedLink{Kind: "external", URL: optionalText(l.URL)}
		if l.PostID == "" && l.RemoteID == "" {
			continue
		}
		l.URL = ""
		if _, seen := positions[l]; !seen {
			targets = append(targets, l)
		}
		positions[l] = append(positions[l], i)
	}
	if len(targets) == 0 {
		return result, nil
	}

	refs, err := json.Marshal(targets)
	if err != nil {
		return nil, err
	}
	// 一次查询解析全部目标，避免对每个行内链接单独往返 SQLite。
	rows, err := tx.QueryContext(ctx, `
        WITH refs AS MATERIALIZED (
            SELECT key AS idx,value->>'postId' AS post_id,value->>'remoteId' AS remote_id,
                (SELECT pk FROM platforms WHERE id=value->>'platformId') AS platform_id
            FROM json_each(?)
        )
        SELECT r.idx,p.id,p.title,NULLIF(p.subtitle,''),CASE WHEN p.subtitle='' THEN p.body END,
            `+PostCoverSQL+`,
            p.pk IS NULL AND EXISTS(
                SELECT 1 FROM authors a JOIN app_state state ON state.key='removed:'||a.pk||':'||r.remote_id
                WHERE a.platform_id=r.platform_id)
        FROM refs r LEFT JOIN posts p ON p.pk=CASE
          WHEN r.post_id IS NOT NULL THEN (SELECT pk FROM posts WHERE id=r.post_id)
          ELSE (SELECT target.pk FROM authors a JOIN posts target ON target.author_id=a.pk
            WHERE a.platform_id=r.platform_id AND target.remote_id=r.remote_id LIMIT 1) END`, string(refs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var i int
		var resolved ResolvedLink
		var body []byte
		var removed bool
		if err := rows.Scan(&i, &resolved.PostID, &resolved.Title, &resolved.Description, &body, &resolved.CoverID, &removed); err != nil {
			return nil, err
		}
		// 自引用取这次提交的新内容。
		if resolved.PostID != nil && *resolved.PostID == p.ID {
			resolved.CoverID = p.CoverID
			resolved.Title, resolved.Description = &p.Title, optionalText(p.Subtitle)
			if resolved.Description == nil {
				resolved.Description = excerpt(p.Body)
			}
		} else if body != nil {
			var blocks content.Body
			if err := json.Unmarshal(body, &blocks); err != nil {
				return nil, err
			}
			resolved.Description = excerpt(blocks)
		}
		for _, index := range positions[targets[i]] {
			switch {
			case resolved.PostID != nil:
				resolved.Kind = "internal"
				result[index] = resolved
			case targets[i].PostID != "" || removed:
				result[index].Kind = "missing"
			}
		}
	}
	return result, rows.Err()
}

// ResolveMissing enriches HTTP output only. The stored post remains portable
// and a detached target simply returns to its ordinary missing state.
func (s *Service) ResolveMissing(ctx context.Context, post *Post) {
	links := post.Body.Links()
	var positions []int
	var targets []content.Link
	for i, link := range links {
		if link.PostID != "" && i < len(post.Links) && post.Links[i].Kind == "missing" {
			targets = append(targets, link)
			positions = append(positions, i)
		}
	}
	if len(positions) == 0 {
		return
	}
	var resolved []ResolvedLink
	err := s.Read(ctx, func(tx *sql.Tx) error {
		var err error
		resolved, err = (&postRow{}).resolveLinks(ctx, tx, targets)
		return err
	})
	if err != nil {
		return
	}
	for i, r := range resolved {
		if r.Kind == "internal" {
			r.DatabaseID = s.db.ID
			post.Links[positions[i]] = r
		}
	}
}
