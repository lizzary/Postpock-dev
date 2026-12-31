package app

import (
	"context"

	"postpock/internal/host"
	"postpock/internal/httpapi"
	"postpock/internal/library"
	"postpock/internal/store"
	"postpock/internal/workspace"
)

var _ httpapi.Storage = (*databases)(nil)

// The recovery endpoint must work even when the primary cannot serve requests.
func (m *databases) DatabasesList(ctx context.Context) ([]httpapi.DatabaseInfo, error) {
	release, err := m.gate.Enter(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	out := make([]httpapi.DatabaseInfo, 0, len(m.members))
	for i, e := range m.members {
		info := httpapi.DatabaseInfo{ID: e.ID, Path: e.Path, Primary: i == 0}
		problem := e.problem
		if e.db != nil {
			problem = e.db.db.Check(ctx)
		} else if problem == nil {
			problem = workspace.ErrUnavailable
		}
		if problem == nil {
			info.Available = true
			info.FreeBytes, _ = host.FreeSpace(e.Path)
		} else {
			info.Problem = httpapi.DatabaseReason(problem)
			if info.Problem == "databaseVersion" {
				info.Message, info.Version = problem.Error(), store.VersionOf(problem)
			}
		}
		out = append(out, info)
	}
	return out, nil
}

func (m *databases) SyncSettings(ctx context.Context, ids []string, all bool) error {
	services, release, err := m.Acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	wanted := map[string]bool{}
	for _, id := range ids {
		if id == "" || id == services.ID || wanted[id] {
			return library.InvalidField("ids")
		}
		wanted[id] = true
	}
	var targets []*database
	for _, e := range m.members[1:] {
		if !all && !wanted[e.ID] {
			continue
		}
		if _, err := services.ByID(e.ID); err != nil {
			return err
		}
		targets = append(targets, e.db)
		delete(wanted, e.ID)
	}
	if len(wanted) > 0 {
		return workspace.ErrOffline
	}
	for _, d := range targets {
		if err := m.active.settings.SyncTo(ctx, d.settings); err != nil {
			return err
		}
	}
	return nil
}
