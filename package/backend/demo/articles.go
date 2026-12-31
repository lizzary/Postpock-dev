package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"postpock/internal/connector"
	"postpock/internal/syncing"
)

func selectAuthor(list []author, key string) (author, error) {
	if n, err := strconv.Atoi(key); err == nil && n > 0 && n <= len(list) {
		return list[n-1], nil
	}
	for _, a := range list {
		if strings.EqualFold("@"+a.Handle, key) {
			return a, nil
		}
	}
	return author{}, errors.New("请使用 X 关注名单中的编号或 @用户名，名单过期时请先刷新")
}

func checkScope(value string, now time.Time) (syncing.Scope, error) {
	switch strings.ToLower(value) {
	case "all":
		return syncing.Scope{}, nil
	case "since":
		return syncing.Scope{SinceLastSync: true}, nil
	case "", "7", "30":
		days, _ := strconv.Atoi(firstNonempty(value, "30"))
		return syncing.Scope{From: new(now.AddDate(0, 0, 1-days).Format(time.DateOnly))}, nil
	}
	return syncing.Scope{}, errors.New("范围应为 7、30、all 或 since")
}

func (c console) articles(ctx context.Context, op string, args []string) error {
	row, err := c.store.load("x")
	if err != nil {
		return err
	}
	if row == nil || row.expired && op != "posts" {
		return errors.New("请先用菜单 2 登录 X")
	}
	if len(row.Authors) == 0 {
		return errors.New("X 关注名单为空，请先用菜单 4 刷新")
	}
	interactive := len(args) == 0
	if interactive {
		showAuthors(row.Authors)
		key, err := c.ask(ctx, "  输入作者编号或 @用户名，回车返回    > ")
		if err != nil || key == "" {
			return err
		}
		args = []string{key}
	}
	target, err := selectAuthor(row.Authors, args[0])
	if err != nil {
		return err
	}
	args = args[1:]
	if op == "pull" && len(args) == 0 || op != "pull" && len(args) > 1 {
		return errors.New("请使用 -h 查看命令参数")
	}
	var scope syncing.Scope
	if op == "check" || op == "flow" {
		value := ""
		if interactive {
			value, err = c.ask(ctx, "  最近 7 / 30 天，all 全部，since 增量，回车默认 30 天    > ")
			if err != nil {
				return err
			}
		} else if len(args) > 0 {
			value = args[0]
		}
		scope, err = checkScope(value, time.Now())
		if err != nil {
			return err
		}
	}
	site, _ := connector.Lookup("x")
	session := &articleSession{Platform: site, store: c.store, previous: row, target: target}
	dir := articleDir(c.dir, row.Account.ID)
	report("作者 @%s  ·  演示文章库  %s", target.Handle, dir)
	run := func() error {
		return withArticleLibrary(ctx, dir, session, func(l *articleLibrary) error {
			id, err := l.authorID(ctx, target, op == "check" || op == "flow")
			if err != nil {
				return err
			}
			if op == "check" || op == "flow" {
				scope.AuthorIDs = []string{id}
				a, err := l.syncer.Checks(ctx, scope)
				if err = l.wait(ctx, a, err); err != nil {
					return fmt.Errorf("检查未完成，未替换原清单，%w", err)
				}
			}
			list, err := l.checklist(ctx, id)
			if err != nil {
				return err
			}
			if interactive {
				return c.browsePosts(ctx, l, id, list, op == "flow")
			}
			switch {
			case op == "pull":
				return l.pull(ctx, id, list, args)
			case op == "posts" && len(args) == 1:
				for _, item := range list {
					if item.RemoteID == args[0] {
						return l.showPost(ctx, item)
					}
				}
				return errors.New("此作者的清单中没有该文章 ID")
			default:
				showItems(list, 0)
				return nil
			}
		})
	}
	if op == "posts" {
		return run()
	}
	return c.withBrowser(ctx, session, run)
}

func showItems(list []syncing.Item, start int) {
	labels := map[string]string{"unsynced": "未同步", "synced": "已同步", "updated": "有更新", "unavailable": "不可用"}
	for i, item := range list {
		published := "-"
		if item.PublishedAt != nil {
			published = item.PublishedAt.Local().Format("2006-01-02")
		}
		label := labels[item.Status]
		if item.Hidden {
			label += " · 原文不可见"
		}
		report("%4d  %s  %s  %s  %s", start+i+1, published, label, item.RemoteID, item.Title)
	}
}

func (c console) browsePosts(ctx context.Context, l *articleLibrary, id string, list []syncing.Item, online bool) error {
	if len(list) == 0 {
		report("清单为空，可换更大的检查范围再试")
		return nil
	}
	const size = 15
	for start := 0; ; {
		end := min(start+size, len(list))
		showItems(list[start:end], start)
		prompt := "输入一篇已保存文章的序号查看正文"
		if online {
			prompt = "输入序号拉取正文和媒体，多篇用逗号分隔，已保存的文章可直接查看"
		}
		text, err := c.ask(ctx, "  "+prompt+"\n  [n] 下一页  [p] 上一页  [回车] 返回    > ")
		if err != nil {
			return err
		}
		switch strings.ToLower(text) {
		case "", "q":
			return nil
		case "n":
			if end < len(list) {
				start = end
			}
			continue
		case "p":
			start = max(0, start-size)
			continue
		}
		keys := strings.Fields(strings.NewReplacer(",", " ", "，", " ").Replace(text))
		var ids []string
		for _, key := range keys {
			n, err := strconv.Atoi(key)
			if err != nil || n < 1 || n > len(list) {
				ids = nil
				break
			}
			ids = append(ids, list[n-1].RemoteID)
		}
		if len(ids) == 0 {
			report("请输入有效的文章序号")
			continue
		}
		if len(ids) == 1 {
			n, _ := strconv.Atoi(keys[0])
			item := list[n-1]
			if !online || item.Status == "synced" {
				if err := l.showPost(ctx, item); err != nil {
					report("%v", err)
				}
				continue
			}
		}
		if !online {
			report("请一次选择一篇已保存的文章")
			continue
		}
		return l.pull(ctx, id, list, ids)
	}
}

func selections(id string, list []syncing.Item, ids []string) ([]syncing.Selection, error) {
	byID := make(map[string]syncing.Item, len(list))
	for _, item := range list {
		byID[item.RemoteID] = item
	}
	var selected []syncing.Selection
	for _, key := range ids {
		item, ok := byID[key]
		if !ok {
			return nil, errors.New("文章 ID 重复或不在该作者清单中，已取消拉取")
		}
		if item.Status != "unsynced" && item.Status != "updated" || item.Ignored || item.LocalModified {
			return nil, fmt.Errorf("文章 %s 不可拉取，请只选择未同步或有更新且未经本地修改的文章", key)
		}
		delete(byID, key)
		selected = append(selected, syncing.Selection{AuthorID: id, RemoteID: key})
	}
	if len(selected) == 0 {
		return nil, errors.New("未选择文章")
	}
	return selected, nil
}

func (l *articleLibrary) pull(ctx context.Context, id string, list []syncing.Item, ids []string) error {
	selected, err := selections(id, list, ids)
	if err != nil {
		return err
	}
	report("正在拉取 %d 篇文章的正文和媒体…", len(selected))
	a, err := l.syncer.Submit(ctx, selected, false)
	result := l.wait(ctx, a, err)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	saved, err := l.checklist(ctx, id)
	if err != nil {
		return errors.Join(result, err)
	}
	wanted := map[string]bool{}
	for _, key := range ids {
		wanted[key] = true
	}
	for i, item := range saved {
		if !wanted[item.RemoteID] {
			continue
		}
		showItems(saved[i:i+1], i)
		if item.Status == "synced" && item.PostID != nil {
			delete(wanted, item.RemoteID)
			if err := l.showPost(ctx, item); err != nil {
				return errors.Join(result, err)
			}
		}
	}
	if result == nil && len(wanted) != 0 {
		return errors.New("有选中的文章未能在本地清单中确认已同步")
	}
	return result
}
