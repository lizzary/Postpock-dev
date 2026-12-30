package httpapi

import (
	"strings"

	"postpock/internal/library"
)

// The client still sees one short-lived undo token. Its components are the
// original per-library tokens. No undo data is stored outside its owner.
func deletePosts(o operation, in idList) (any, error) {
	if len(o.All()) == 1 {
		return o.Library.DeletePosts(o, in.IDs)
	}
	if len(in.IDs) == 0 || len(in.IDs) > 200 {
		return nil, invalid("ids")
	}
	groups, err := o.Libraries().Partition(o, "post", "ids", in.IDs)
	if err != nil {
		return nil, err
	}
	var out library.Undo
	var tokens []string
	for i, d := range o.All() {
		if ids := groups[i]; len(ids) != 0 {
			undo, err := d.Library.DeletePosts(o, ids)
			if err != nil {
				if len(tokens) > 0 {
					return nil, &problem{status: 409, Code: "partialDelete", Message: "Some libraries completed deletion.", Data: out}
				}
				return nil, err
			}
			tokens = append(tokens, undo.Token)
			out.Token = strings.Join(tokens, ".")
			if out.ExpiresAt.IsZero() || undo.ExpiresAt.Before(out.ExpiresAt) {
				out.ExpiresAt = undo.ExpiresAt
			}
		}
	}
	return out, nil
}

func restorePosts(o operation, in undoRequest) (any, error) {
	if in.Token == "" {
		return nil, invalid("token")
	}
	tokens := strings.SplitN(in.Token, ".", 201)
	if len(tokens) > 200 {
		return nil, invalid("token")
	}
	if len(tokens) > len(o.All()) {
		return nil, library.ErrNotFound
	}
	if len(tokens) == 1 && len(o.All()) == 1 {
		return o.Library.RestorePosts(o, in.Token)
	}
	groups, err := o.Libraries().Partition(o, "undo", "token", tokens)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for i, d := range o.All() {
		for _, token := range groups[i] {
			restored, err := d.Library.RestorePosts(o, token)
			if err != nil {
				return nil, err
			}
			ids = append(ids, restored...)
		}
	}
	return ids, nil
}
