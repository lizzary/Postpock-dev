package indexing

import (
	"cmp"
	"context"
	"slices"

	"postpock/internal/library"
)

// Collection holds the services leased for one request. Each service
// schedules and commits its own work independently.
type Collection []*Service

type DatabaseOverview struct {
	DatabaseID string `json:"databaseId"`
	Stats
	Reminder *Reminder `json:"reminder"`
	Schedule Schedule  `json:"schedule"`
}

type Summary struct {
	Overview
	Databases []DatabaseOverview `json:"databases,omitempty"`
}

func (c Collection) Overview(ctx context.Context) (Summary, error) {
	var out Summary
	for i, s := range c {
		v, err := s.Overview(ctx)
		if err != nil {
			return Summary{}, err
		}
		if len(c) == 1 {
			return Summary{Overview: v}, nil
		}
		out.Databases = append(out.Databases, DatabaseOverview{s.db.ID, v.Stats, v.Reminder, v.Schedule})
		out.Total += v.Total
		out.Indexed += v.Indexed
		out.Unindexed += v.Unindexed
		out.Files += v.Files
		out.IndexedFiles += v.IndexedFiles
		out.Pending += v.Pending
		if last := v.LastIndexedAt; last != nil && (out.LastIndexedAt == nil || last.After(*out.LastIndexedAt)) {
			out.LastIndexedAt = last
		}
		if i == 0 {
			out.Settings = v.Settings
			out.Schedule.CountStep = v.Schedule.CountStep
			out.Schedule.NextCount = v.Schedule.CountStep
		}
		// Each counter advances independently. Show the nearest possible
		// trigger and retain the exact thresholds for each library.
		out.Schedule.NextCount = min(out.Schedule.NextCount, v.Schedule.NextCount-v.Unindexed)
		if due := v.Schedule.TimeDueAt; due != nil && (out.Schedule.TimeDueAt == nil || due.Before(*out.Schedule.TimeDueAt)) {
			out.Schedule.TimeDueAt = due
		}
		if r := v.Reminder; r != nil {
			if out.Reminder == nil {
				out.Reminder = &Reminder{}
			}
			if out.Reminder.At.Before(r.At) {
				out.Reminder.At = r.At
			}
			out.Reminder.Count = out.Reminder.Count || r.Count
			out.Reminder.Time = out.Reminder.Time || r.Time
		}
	}
	out.Schedule.NextCount += out.Unindexed
	return out, nil
}

func (c Collection) Posts(ctx context.Context, platforms *library.PlatformMap, platform, author string, parts bool) ([]Post, error) {
	out := []Post{}
	for _, s := range c {
		ids := []string{""}
		if platform != "" {
			ids = platforms.LocalIDs(s.db.ID, []string{platform})
		}
		for _, id := range ids {
			posts, err := s.Posts(ctx, id, author, parts)
			if err != nil {
				return nil, err
			}
			for i := range posts {
				p := &posts[i]
				p.DatabaseID = s.db.ID
				if display := platforms.DisplayID(p.PlatformID); display != p.PlatformID {
					p.LocalPlatformID, p.PlatformID = p.PlatformID, display
				}
			}
			out = append(out, posts...)
		}
	}
	slices.SortFunc(out, func(a, b Post) int {
		return cmp.Or(b.PublishedAt.Compare(a.PublishedAt), cmp.Compare(a.ID, b.ID), cmp.Compare(a.DatabaseID, b.DatabaseID))
	})
	return out, nil
}
