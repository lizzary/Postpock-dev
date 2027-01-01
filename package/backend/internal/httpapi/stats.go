package httpapi

import "postpock/internal/stats"

func (s Services) reports() stats.Collection {
	var c stats.Collection
	for _, member := range s.All() {
		c.Services = append(c.Services, member.Stats)
	}
	return c
}

func statsReports(o operation) (stats.Collection, error) {
	c := o.reports()
	if len(c.Services) > 1 {
		platforms, err := o.Libraries().VisiblePlatforms(o)
		if err != nil {
			return c, err
		}
		c.Platforms = platforms
	}
	return c, nil
}

func statsPage(o operation) (stats.Page, error) {
	var p stats.Page
	var err error
	if p.Number, err = number(o.q, "page"); err != nil {
		return p, err
	}
	p.Size, err = number(o.q, "pageSize")
	return p, err
}

func statsScope(o operation) stats.Scope {
	return stats.Scope{PlatformID: o.q.Get("platformId"), AuthorID: o.q.Get("authorId")}
}

type usageRequest struct {
	Seconds int `json:"seconds"`
}

func (a *API) statsRoutes() {
	noBody(a, "GET /api/stats/overview", func(o operation) (any, error) {
		return o.reports().Overview(o)
	})
	noBody(a, "GET /api/stats/days/{id}", func(o operation) (any, error) {
		page, err := statsPage(o)
		if err != nil {
			return nil, err
		}
		c, err := statsReports(o)
		if err != nil {
			return nil, err
		}
		return c.Day(o, o.id, page)
	}, "page", "pageSize")
	noBody(a, "GET /api/stats/space", func(o operation) (any, error) {
		details, err := flag(o.q, "details")
		if err != nil {
			return nil, err
		}
		scope := statsScope(o)
		scope.Details = details
		c, err := statsReports(o)
		if err != nil {
			return nil, err
		}
		return c.Space(o, scope)
	}, "platformId", "authorId", "details")
	noBody(a, "GET /api/stats/files", func(o operation) (any, error) {
		page, err := statsPage(o)
		if err != nil {
			return nil, err
		}
		c, err := statsReports(o)
		if err != nil {
			return nil, err
		}
		return c.Files(o, stats.FileQuery{
			Page: page, Scope: statsScope(o), PostID: o.q.Get("postId"), Type: o.q.Get("type"),
			Extension: o.q.Get("extension"), Size: o.q.Get("size"),
		})
	}, "platformId", "authorId", "postId", "type", "extension", "size", "page", "pageSize")
	route(a, "POST /api/stats/usage", func(o operation, in usageRequest) (any, error) {
		return nil, o.Stats.Usage(o, in.Seconds)
	})
}
