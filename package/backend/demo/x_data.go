package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	xHandle   = regexp.MustCompile(`^[A-Za-z0-9_]{1,15}$`)
	xUserNode = regexp.MustCompile(`^User:([0-9]+)$`)
	errXOwner = errors.New("X 关注名单的账号与登录账号不一致")
)

type xUser struct {
	Type string `json:"__typename"`
	ID   string `json:"rest_id"`
	Core struct {
		Handle string `json:"screen_name"`
		Name   string
	}
	Legacy struct {
		ID     string `json:"id_str"`
		Handle string `json:"screen_name"`
		Name   string
	}
}

// Only the identity and following-list fields of the site's own responses are needed.
type xPayload struct {
	Errors []struct{ Code int }
	Data   struct {
		Home   *struct{}
		Viewer *struct {
			UserResults struct{ Result xUser } `json:"user_results"`
		}
		User struct {
			Result struct {
				ID         string `json:"rest_id"`
				Timeline   *xTimeline
				TimelineV2 *xTimeline `json:"timeline_v2"`
			}
		}
		ByName struct {
			Result struct {
				NodeID   string     `json:"id"`
				Timeline *xTimeline `json:"following_timeline"`
			}
		} `json:"user_result_by_screen_name"`
	}
}

// Following carries the numeric ID in the request. followingQuery identifies
// the profile by handle and returns its ID as a Relay "User:<id>" node.
func (p *xPayload) followingOwner(me account, vars xVariables) (string, error) {
	id := vars.UserID
	if vars.ScreenName != "" {
		if !strings.EqualFold("@"+vars.ScreenName, me.Name) {
			return "", errXOwner
		}
		raw, err := base64.StdEncoding.DecodeString(p.Data.ByName.Result.NodeID)
		node := xUserNode.FindSubmatch(raw)
		if err != nil || node == nil {
			return "", errors.New("无法确认 X 关注名单的账号 ID")
		}
		owner := string(node[1])
		if id != "" && id != owner {
			return "", errXOwner
		}
		id = owner
	}
	actual := p.Data.User.Result.ID
	if id == "" || (actual != "" && actual != id) || (me.ID != "" && me.ID != id) {
		return "", errXOwner
	}
	return id, nil
}

func (p *xPayload) check() error {
	for _, problem := range p.Errors {
		switch problem.Code {
		case 32, 89, 215:
			return errSignedOut
		case 88:
			return errRateLimit
		default:
			return fmt.Errorf("X 返回错误 %d，未能确认列表完整", problem.Code)
		}
	}
	return nil
}

type xTimeline struct {
	Timeline     *xTimeline
	Instructions []struct {
		Type, Direction      string
		TypeName             string `json:"__typename"`
		Entries, ModuleItems []xEntry
		Entry                *xEntry
	}
}

type xEntry struct {
	EntryID, CursorType, Value string
	EntryIDByName              string `json:"entry_id"`
	CursorTypeByName           string `json:"cursor_type"`
	PromotedMetadata           *struct{}
	Content, Item, ItemContent *xEntry
	Items                      []xEntry
	UserResults                *struct{ Result *xUser } `json:"user_results"`
}

type xBatch struct {
	users       []author
	cursor      string
	end         bool
	unavailable int
}

func (b *xBatch) add(e *xEntry) error {
	if e == nil || e.PromotedMetadata != nil {
		return nil
	}
	if firstNonempty(e.CursorType, e.CursorTypeByName) == "Bottom" {
		if e.Value == "" {
			return errors.New("X 返回空白分页游标")
		}
		b.cursor = e.Value
		return nil
	}
	if e.UserResults != nil {
		u := e.UserResults.Result
		if u == nil || u.Type == "UserTombstone" || u.Type == "UserUnavailable" {
			b.unavailable++
			return nil
		}
		handle := firstNonempty(u.Core.Handle, u.Legacy.Handle)
		id := firstNonempty(u.ID, u.Legacy.ID)
		if !xHandle.MatchString(handle) || id == "" {
			return errors.New("X 关注条目缺少账号 ID 或用户名")
		}
		b.users = append(b.users, author{ID: id, Handle: handle, Name: firstNonempty(u.Core.Name, u.Legacy.Name, handle), Following: true})
		return nil
	}
	for _, child := range []*xEntry{e.Content, e.Item, e.ItemContent} {
		if err := b.add(child); err != nil {
			return err
		}
	}
	for i := range e.Items {
		if err := b.add(&e.Items[i]); err != nil {
			return err
		}
	}
	return nil
}

func (p *xPayload) following() (xBatch, error) {
	var batch xBatch
	root := p.Data.User.Result.Timeline
	if root == nil {
		root = p.Data.User.Result.TimelineV2
	}
	if root == nil {
		root = p.Data.ByName.Result.Timeline
	}
	if root != nil && root.Timeline != nil {
		root = root.Timeline
	}
	if root == nil || root.Instructions == nil {
		return batch, errors.New("无法识别 X 关注列表结构，停止读取")
	}
	recognized := false
	for _, ins := range root.Instructions {
		if firstNonempty(ins.Type, ins.TypeName) == "TimelineTerminateTimeline" && strings.EqualFold(ins.Direction, "Bottom") {
			batch.end = true
		}
		if ins.Entries != nil || ins.Entry != nil || ins.ModuleItems != nil {
			recognized = true
		}
		if err := batch.add(ins.Entry); err != nil {
			return batch, err
		}
		for _, group := range [][]xEntry{ins.Entries, ins.ModuleItems} {
			for i := range group {
				before := len(batch.users) + batch.unavailable
				if err := batch.add(&group[i]); err != nil {
					return batch, err
				}
				if strings.HasPrefix(firstNonempty(group[i].EntryID, group[i].EntryIDByName), "user-") && before == len(batch.users)+batch.unavailable {
					return batch, errors.New("无法识别 X 关注条目，停止读取")
				}
			}
		}
	}
	if !recognized && !batch.end {
		return batch, errors.New("X 没有返回关注条目或结束标记")
	}
	if !batch.end && batch.cursor == "" {
		return batch, errors.New("X 关注列表缺少分页游标或结束标记")
	}
	batch.end = batch.end || strings.HasPrefix(batch.cursor, "0|") || strings.HasPrefix(batch.cursor, "-1|")
	return batch, nil
}
