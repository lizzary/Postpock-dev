package x

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"postpock/internal/connector/internal/site"
)

func TestTimelineProfileOwnership(t *testing.T) {
	var byName, byID payload
	if err := json.Unmarshal([]byte(originalsByName("", "0|end")), &byName); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(timelineFixture("", "0|end")), &byID); err != nil {
		t.Fatal(err)
	}
	num := variables{UserID: "42"}
	named := variables{ScreenName: "Artist"}
	const profileURL = home + "artist"
	for _, tc := range []struct {
		desc    string
		payload *payload
		vars    variables
		target  site.Author
		url     string
		good    bool
	}{
		{"timeline node", &byName, named, poster, profileURL, true},
		{"numeric roster", &byID, num, poster, profileURL, true},
		{"no roster or handle", &byID, num, site.Author{Handle: "artist"}, profileURL, false},
		{"query owner changed", &byID, variables{UserID: "1"}, poster, profileURL, false},
		{"ID changed", &byName, named, site.Author{ID: "7", Handle: "artist"}, profileURL, false},
		{"another handle", &byName, variables{ScreenName: "other"}, poster, profileURL, false},
		{"not first page", &byID, variables{UserID: "42", Cursor: "private"}, poster, profileURL, false},
		{"redirected", &byID, num, poster, home + "other", false},
		{"off site", &byID, num, poster, "https://example.org/artist", false},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			p, err := timelineProfile(tc.payload, tc.vars, tc.target, tc.url)
			if tc.good {
				if err != nil || p.ID != "42" || p.Handle != "artist" || p.URL != profileURL {
					t.Fatalf("%+v, %v", p, err)
				}
			} else if !errors.Is(err, site.ErrIncomplete) || strings.Contains(err.Error(), "private") || p.ID != "" {
				t.Fatalf("unexpected result %+v %v", p, err)
			}
		})
	}
	byID.Data.User.Result.TimelineV2 = &timeline{}
	if _, err := timelineProfile(&byID, num, poster, profileURL); !errors.Is(err, site.ErrIncomplete) {
		t.Fatal("accepted empty owner response")
	}
}
