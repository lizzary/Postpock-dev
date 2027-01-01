package syncing

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	pw "github.com/mxschmitt/playwright-go"
	"postpock/internal/connect"
	"postpock/internal/connector"
	"postpock/internal/host"
	"postpock/internal/library"
	"postpock/internal/store"
	"postpock/internal/tasks"
)

var nothingSaved = errors.New("no articles saved")
var fileUnavailable = errors.New("article file unavailable")

func reason(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, nothingSaved):
		return "nothingSaved"
	case errors.Is(err, fileUnavailable):
		return "fileUnavailable"
	case errors.Is(err, connector.ErrSignedOut):
		return "connectionExpired"
	case errors.Is(err, connector.ErrNoAccess):
		return "noAccess"
	case errors.Is(err, connector.ErrGone):
		return "gone"
	case errors.Is(err, connector.ErrChecksum):
		return "checksum"
	case errors.Is(err, library.ErrNotFound):
		return "notFound"
	case errors.Is(err, library.ErrConflict):
		return "conflict"
	case errors.Is(err, library.ErrTooLarge):
		return "tooLarge"
	case host.DiskFull(err), store.DiskFull(err):
		return "diskFull"
	}
	if _, ok := errors.AsType[*connector.DiskFullError](err); ok {
		return "diskFull"
	}
	return connect.ErrorCode(err)
}

func fatal(err error) bool {
	switch reason(err) {
	case "notConnected", "connectionExpired", "accountChanged", "challenge", "rateLimited", "diskFull", "browserWindow", "driverDownload", "browserMissing":
		return true
	}
	return errors.Is(err, connect.ErrConflict)
}

type article struct {
	work
	author author
	batch  connector.Batch
}

// Resolve pending targets a second time once this platform's lane is free.
func (j *run) pending(ctx context.Context) ([]article, error) {
	release, err := j.gate.EnterTask(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	var pending []article
	byID := map[string]author{}
	for _, a := range j.authors {
		byID[a.local] = a
	}
	err = j.db.Read(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, itemQuery)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, w := range j.items {
			a := byID[w.AuthorID]
			original := w.postID
			err := w.read(ctx, stmt, a)
			if err != nil && !errors.Is(err, library.ErrNotFound) {
				return err
			}
			key := ""
			switch {
			case j.kind == "update-fetch":
				if err != nil || w.postID == "" || w.postID != original && original != "" || j.deleted(w.AuthorID, original) {
					key = "missing"
				}
			case err != nil || w.ignored || w.postID != "" || original != "" || j.deleted(w.AuthorID, ""):
				key = "skipped"
			case w.reason != "":
				key = "skipped"
				j.issues = append(j.issues, tasks.Issue{AuthorID: w.AuthorID, RemoteID: w.RemoteID, Reason: w.reason})
			}
			if key != "" {
				j.counts[key]++
				j.done++
				continue
			}
			pending = append(pending, article{work: w, author: a})
		}
		return nil
	})
	return pending, err
}

// Each run reads fresh drafts. Publication dates only bound timeline paging.
func (j *run) openBatches(items []article) {
	groups := map[string][]int{}
	for i, item := range items {
		groups[item.AuthorID] = append(groups[item.AuthorID], i)
	}
	for _, a := range j.authors {
		indexes := groups[a.local]
		if len(indexes) == 0 {
			continue
		}
		ids := make([]string, 0, len(indexes))
		var span connector.PostRange
		for _, i := range indexes {
			item := &items[i]
			ids = append(ids, item.RemoteID)
			if item.published != nil {
				at := time.UnixMilli(*item.published)
				if span.From.IsZero() || at.Before(span.From) {
					span.From = at
				}
			}
		}
		batch := j.OpenBatch(a.Author, ids, span)
		for _, i := range indexes {
			items[i].batch = batch
		}
	}
}

func (j *run) process(ctx context.Context) error {
	items, err := j.pending(ctx)
	if err != nil {
		return err
	}
	j.progress("trial", 0)
	j.openBatches(items)
	n := min(5, len(items))
	for _, item := range items[:n] {
		if err := j.one(ctx, item, true); err != nil {
			return err
		}
	}
	if len(items) > n {
		j.progress("downloading", 0)
		if err := j.workers(ctx, items[n:]); err != nil {
			return err
		}
	}
	if j.kind == "sync" && j.counts["saved"] == 0 {
		return nothingSaved
	}
	if j.kind == "update-fetch" && len(items) > 0 && j.counts["failed"] == int64(len(items)) {
		return connector.ErrIncomplete
	}
	return context.Cause(ctx)
}

func (j *run) workers(parent context.Context, items []article) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	queue := make(chan article)
	var wg sync.WaitGroup
	for range min(j.prefs.Snapshot().SyncThreads, len(items)) {
		wg.Go(func() {
			defer func() {
				if recover() != nil {
					cancel(errors.New("unexpected error in sync worker"))
				}
			}()
			for item := range queue {
				if err := j.one(ctx, item, false); err != nil {
					cancel(err)
					return
				}
			}
		})
	}
send:
	for _, item := range items {
		select {
		case <-ctx.Done():
			break send
		case queue <- item:
		}
	}
	close(queue)
	wg.Wait()
	return context.Cause(ctx)
}

func (j *run) one(ctx context.Context, item article, trial bool) error {
	if err := context.Cause(ctx); err != nil {
		return err
	}
	key, err := j.handle(ctx, item)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	code := reason(err)
	if err != nil && key == "" {
		key = "failed"
		j.log.Warn("Article processing failed", "authorId", item.AuthorID, "remoteId", item.RemoteID, "code", code)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if err != nil {
		j.issues = append(j.issues, tasks.Issue{AuthorID: item.AuthorID, RemoteID: item.RemoteID, Reason: code})
	}
	j.counts[key]++
	j.done++
	j.report()
	if errors.Is(err, connector.ErrIncomplete) {
		j.broken++
	} else {
		j.broken = 0
	}
	if fatal(err) || j.broken >= 5 || trial && errors.Is(err, connector.ErrNetwork) {
		return err
	}
	return nil
}

func (j *run) handle(ctx context.Context, item article) (string, error) {
	absent := "skipped" // what a post counts as that is no longer there to work on
	if j.kind == "update-fetch" {
		absent = "missing"
	}
	if j.deleted(item.AuthorID, item.postID) {
		return absent, nil
	}
	if j.kind == "sync" {
		if ignored, err := j.ignored(ctx, item); err != nil {
			return "", err
		} else if ignored {
			return absent, nil
		}
	}
	var d connector.Draft
	err := j.read(ctx, func(ctx context.Context, page pw.Page) error {
		var err error
		d, err = item.batch.Read(ctx, page, item.RemoteID, &j.limit)
		return err
	})
	if errors.Is(err, connector.ErrNoAccess) || errors.Is(err, connector.ErrGone) {
		return j.unavailable(ctx, item, reason(err))
	}
	if err != nil {
		return "", err
	}
	hash, err := sourceHash(d, item.RemoteID)
	if err != nil {
		return "", err
	}
	key := "saved"
	switch {
	case j.kind == "sync":
		err = j.save(ctx, item, d, hash)
	case hash == item.hash && !(item.Restore && item.modified):
		key, err = "unchanged", j.confirm(ctx, item, d)
	default:
		key, err = j.propose(ctx, item, d, hash)
	}
	switch {
	case errors.Is(err, library.ErrNotFound):
		return absent, nil
	case errors.Is(err, connector.ErrNoAccess), errors.Is(err, connector.ErrGone):
		return "skipped", err
	case err != nil:
		return "", err
	}
	return key, nil
}

// Whether a post can still be seen belongs to the list. What is saved of it
// stays, and so does an update that waits: it may be the last one there is.
func (j *run) unavailable(ctx context.Context, item article, why string) (string, error) {
	release, err := j.gate.EnterTask(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	err = j.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE listed_posts SET reason=? WHERE remote_id=? AND author_id=(
   SELECT a.pk FROM authors a JOIN platforms pl ON a.platform_id=pl.pk WHERE a.id=? AND pl.id=?)`,
			why, item.RemoteID, item.AuthorID, item.author.platform)
		return err
	})
	if err != nil {
		return "", err
	}
	j.changed(item.AuthorID)
	key := "skipped"
	if j.kind == "update-fetch" {
		key = "hidden"
	}
	if why == "gone" {
		return key, connector.ErrGone
	}
	return key, connector.ErrNoAccess
}
