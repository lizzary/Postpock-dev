package search

import (
	"cmp"
	"slices"
)

// A database's top N contains every candidate it could contribute to the
// global top N. Keep exact-match exclusions in each original result: SQLite
// primary keys are local and two libraries can have the same row number.
func MergeWords(parts []WordResult) WordResult {
	if len(parts) == 1 {
		return parts[0]
	}
	result := WordResult{Posts: []PostHit{}, Authors: []AuthorHit{}}
	for _, part := range parts {
		result.Total += part.Total
		result.Posts = append(result.Posts, part.Posts...)
		result.Authors = append(result.Authors, part.Authors...)
	}
	slices.SortStableFunc(result.Posts, func(a, b PostHit) int {
		return cmp.Or(cmp.Compare(b.rank, a.rank), b.PublishedAt.Compare(a.PublishedAt))
	})
	slices.SortStableFunc(result.Authors, func(a, b AuthorHit) int {
		return cmp.Or(cmp.Compare(a.Name.Text, b.Name.Text), cmp.Compare(a.ID, b.ID))
	})
	result.Posts = result.Posts[:min(len(result.Posts), 60)]
	result.Authors = result.Authors[:min(len(result.Authors), 6)]
	return result
}

func MergeMeaning(parts []MeaningResult) MeaningResult {
	result := MeaningResult{Posts: []MeaningHit{}}
	for _, part := range parts {
		result.Total += part.Total
		result.Posts = append(result.Posts, part.Posts...)
	}
	slices.SortStableFunc(result.Posts, func(a, b MeaningHit) int { return cmp.Compare(b.Score, a.Score) })
	result.Posts = result.Posts[:min(len(result.Posts), mostSimilarPosts)]
	return result
}

func MergeImages(hits []ImageHit, picture bool) []ImageHit {
	slices.SortStableFunc(hits, func(a, b ImageHit) int { return cmp.Compare(b.Score, a.Score) })
	if !picture {
		seen := map[string]bool{}
		hits = slices.DeleteFunc(hits, func(h ImageHit) bool {
			if seen[h.original] {
				return true
			}
			seen[h.original] = true
			return false
		})
	}
	return hits[:min(len(hits), mostPictures)]
}

func MergeFavorites(hits []FavoriteHit) []FavoriteHit {
	slices.SortStableFunc(hits, compareFavorite)
	return hits
}
