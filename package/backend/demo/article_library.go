package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"postpock/internal/events"
	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/media"
	"postpock/internal/settings"
	dbstore "postpock/internal/store"
	"postpock/internal/syncing"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

type articleLibrary struct {
	dir    string
	db     *dbstore.DB
	lib    *library.Service
	queue  *tasks.Scheduler
	syncer *syncing.Service
}

func articleDir(dir, accountID string) string {
	key := sha256.Sum256([]byte(accountID))
	return filepath.Join(dir, "x-library", fmt.Sprintf("%x", key[:16]))
}

func withArticleLibrary(ctx context.Context, dir string, session *articleSession, run func(*articleLibrary) error) error {
	d, err := workspace.Reserve(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	db, err := dbstore.Open(ctx, d.File(), 4)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := d.Prepare(); err != nil {
		return err
	}
	bus, log := &events.Bus{}, slog.New(slog.DiscardHandler)
	prefs, err := settings.Open(ctx, db, bus, nil)
	if err != nil {
		return err
	}
	lib := library.New(db, d.Root, bus, log)
	defer lib.Wait()
	queue := tasks.New(4, bus, log)
	defer queue.Shutdown(context.Background())
	files := &filestore.Processor{Root: d.Root, Media: media.New(programDir()), Tasks: queue, Log: log}
	sites := syncing.NewSinglePlatform(prefs, session, session)
	svc := syncing.New(db, lib, files, sites, workspace.NewGate(), bus)
	return run(&articleLibrary{dir: dir, db: db, lib: lib, queue: queue, syncer: svc})
}

// A handle can change owners. Never match another author's saved posts by name.
func (l *articleLibrary) authorID(ctx context.Context, target author, create bool) (string, error) {
	var id, handle, remote string
	err := l.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT id,handle,coalesce(remote_id,'') FROM authors
          WHERE platform_id=(SELECT pk FROM platforms WHERE id='x')
          AND (remote_id=? OR lower(handle)=lower(?)) ORDER BY remote_id=? DESC LIMIT 1`,
			target.ID, target.Handle, target.ID).Scan(&id, &handle, &remote)
	})
	if err == nil {
		if remote != "" && remote != target.ID || !strings.EqualFold(handle, target.Handle) {
			return "", errors.New("演示库中的作者 ID 与用户名不匹配，请刷新名单并核对作者")
		}
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if !create {
		return "", errors.New("此作者还没有清单，请先检查文章同步状态")
	}
	a, err := l.lib.SaveAuthor(ctx, "author_"+ulid.Make().String(), true,
		library.AuthorInput{PlatformID: new("x"), Handle: &target.Handle, Name: &target.Name}, nil)
	return a.ID, err
}

func (l *articleLibrary) checklist(ctx context.Context, id string) ([]syncing.Item, error) {
	lists, err := l.syncer.Checklists(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	if len(lists) != 1 || lists[0].CheckedAt == nil {
		return nil, errors.New("尚未完成检查，请先检查文章同步状态")
	}
	report("本地清单  ·  %s  ·  共 %d 篇", lists[0].CheckedAt.Local().Format("2006-01-02 15:04:05"), len(lists[0].Items))
	return lists[0].Items, nil
}

func (l *articleLibrary) showPost(ctx context.Context, item syncing.Item) error {
	if item.PostID == nil {
		return errors.New("此文章还没有拉取到本地")
	}
	p, err := l.lib.Post(ctx, *item.PostID)
	if err != nil {
		return err
	}
	report("已保存  ·  %s  ·  %s  ·  %d 个文件", item.RemoteID, p.Title, len(p.Files))
	for _, line := range strings.Split(p.Body.Text(), "\n") {
		if line != "" {
			report("  %s", line)
		}
	}
	for _, f := range p.Files {
		path, err := f.Path(p.AuthorID, p.ID)
		if err != nil {
			return err
		}
		report("  %s  ·  %d 字节  ·  %s", f.Filename(), f.Size, filepath.Join(l.dir, path))
	}
	return nil
}

func (l *articleLibrary) wait(ctx context.Context, accepted syncing.Accepted, err error) error {
	if err != nil {
		return err
	}
	if len(accepted.TaskIDs) != 1 {
		return errors.New("未生成单个 X 任务")
	}
	id := accepted.TaskIDs[0]
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	last := ""
	for {
		for _, v := range l.queue.List() {
			if v.ID != id {
				continue
			}
			if v.Finished != nil {
				return taskResult(v)
			}
			msg := ""
			if v.Stage == "waiting" && v.ResumeAt != nil {
				msg = "平台限流，等待至 " + v.ResumeAt.Local().Format("15:04:05")
			} else if v.Type == "sync" && (v.Stage == "trial" || v.Stage == "downloading") {
				msg = fmt.Sprintf("正在读取正文和媒体，已处理 %d/%d 篇", v.Done, v.Total)
			}
			if msg != "" && msg != last {
				report("%s", msg)
			}
			last = msg
		}
		select {
		case <-ctx.Done():
			_ = l.queue.Cancel(id)
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func taskResult(v tasks.View) error {
	reasons := map[string]string{
		"incomplete": "平台返回的内容不完整", "network": "无法访问平台，请检查网络和代理",
		"challenge": "平台限制访问或需要验证", "connectionExpired": "会话已失效，请重新登录",
		"rateLimited": "平台限制请求频率，请稍后再试", "conflict": "连接或账号已发生变化",
		"nothingSaved": "没有文章成功保存", "gone": "原文已删除", "noAccess": "当前账号无法查看",
		"fileUnavailable": "媒体不可用", "diskFull": "磁盘空间不足", "checksum": "下载文件不完整",
	}
	reason := func(code string) string {
		if label := reasons[code]; label != "" {
			return label + " (" + code + ")"
		}
		return firstNonempty(code, v.State)
	}
	for _, issue := range v.Issues {
		if issue.RemoteID != "" {
			report("文章 %s  ·  %s", issue.RemoteID, reason(issue.Reason))
		}
	}
	n := v.Result
	if v.Type == "sync" {
		report("拉取结果  ·  新保存 %d  ·  更新 %d  ·  跳过 %d  ·  保留 %d  ·  失败 %d", n["saved"], n["updated"], n["skipped"], n["kept"], n["failed"])
	}
	if v.State != tasks.Done {
		return errors.New(reason(v.Error))
	}
	if v.Type == "status-check" {
		report("本次检查  ·  未同步 %d  ·  已同步 %d  ·  有更新 %d  ·  不可用 %d", n["unsynced"], n["synced"], n["updated"], n["unavailable"])
	}
	if n["failed"] > 0 || len(v.Issues) > 0 {
		return errors.New("部分文章未能处理，请查看上方原因")
	}
	return nil
}
