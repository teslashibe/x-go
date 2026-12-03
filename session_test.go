package x

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// viewerBody answers the Viewer query for viewerID. Its result carries a
// handle and a name as well, so every test also shows that validateSession
// reads only the Viewer's rest_id: no other Viewer field reaches Me.
func viewerBody(viewerID string) string {
	return `{"data":{"viewer":{"user_results":{"result":{"__typename":"User","rest_id":"` + viewerID +
		`","legacy":{"screen_name":"viewer-field-handle","name":"Viewer Field Name"}}}}}}`
}

// profileBody answers the UserByRestId lookup with HTTP 200 and body.
func profileBody(body string) func() (*http.Response, error) {
	return func() (*http.Response, error) { return jsonResponse(http.StatusOK, body), nil }
}

// validateWithProfile runs validateSession for a Viewer with viewerID whose
// UserByRestId lookup answers profile, and returns Me. It fails the test
// unless validation succeeds after exactly one lookup, made for viewerID.
func validateWithProfile(t *testing.T, viewerID string, profile func() (*http.Response, error)) *User {
	t.Helper()
	lookups := 0
	c := fixtureViewerClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Viewer"):
			return jsonResponse(http.StatusOK, viewerBody(viewerID)), nil
		case strings.HasSuffix(r.URL.Path, "/UserByRestId"):
			lookups++
			var vars struct {
				UserID string `json:"userId"`
			}
			if err := json.Unmarshal([]byte(r.URL.Query().Get("variables")), &vars); err != nil || vars.UserID != viewerID {
				t.Errorf("profile lookup for %q (%v), want the Viewer %q", vars.UserID, err, viewerID)
			}
			return profile()
		}
		t.Errorf("unexpected request %s", r.URL.Path)
		return nil, errors.New("unexpected request")
	}))
	if err := c.validateSession(context.Background()); err != nil {
		t.Fatalf("validateSession: %v", err)
	}
	if lookups != 1 {
		t.Fatalf("profile lookups = %d, want 1", lookups)
	}
	me, err := c.Me(context.Background())
	if err != nil || me == nil {
		t.Fatalf("Me = %v, %v", me, err)
	}
	return me
}

// wantViewerIDOnly fails unless Me is the Viewer's ID and nothing else.
func wantViewerIDOnly(t *testing.T, me *User, viewerID string) {
	t.Helper()
	if !reflect.DeepEqual(*me, User{ID: viewerID}) {
		t.Fatalf("Me = %+v, want only the Viewer ID %q", *me, viewerID)
	}
}

// An unavailable (suspended or restricted) account's profile lookup answers
// HTTP 200 with a UserUnavailable result: no request error, and valid JSON.
// Me still gives the Viewer's numeric ID; before x-go#51 it gave "" and a
// nil error. An explicit __typename other than User decides, even when the
// result carries the Viewer's rest_id and profile fields.
func TestValidateSessionUnavailableProfileKeepsViewerID(t *testing.T) {
	cases := []struct{ name, body string }{
		{"suspended", `{"data":{"user":{"result":{"__typename":"UserUnavailable","reason":"Suspended","message":"User is suspended"}}}}`},
		{"unavailable with fields", `{"data":{"user":{"result":{"__typename":"UserUnavailable","rest_id":"42","legacy":{"screen_name":"unavailable-handle","name":"Unavailable"}}}}}`},
		{"other non-User typename", `{"data":{"user":{"result":{"__typename":"FixtureOtherUserState","rest_id":"42","legacy":{"screen_name":"other-state-handle"}}}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			me := validateWithProfile(t, "42", profileBody(tc.body))
			wantViewerIDOnly(t, me, "42")
		})
	}
}

// The Viewer's own profile (its rest_id is the Viewer's) fills Me in full.
func TestValidateSessionOwnProfileFillsMe(t *testing.T) {
	// X's recorded UserByScreenName body, a User with the UserByRestId shape:
	// Me must equal what GetProfile parses from it.
	t.Run("recorded User", func(t *testing.T) {
		body := fixture(t, "user_by_screen_name.json")
		want, err := ParseUserByScreenName(body)
		if err != nil {
			t.Fatal(err)
		}
		if want.ID == "" || want.ScreenName != fixtureScreenName || want.Name == "" || want.FollowersCount == 0 || want.CreatedAt.IsZero() {
			t.Fatalf("fixture profile %+v is not a full profile", *want)
		}
		me := validateWithProfile(t, want.ID, profileBody(string(body)))
		if !reflect.DeepEqual(me, want) {
			t.Fatalf("Me = %+v, want the full profile %+v", *me, *want)
		}
	})
	// A result without __typename, as callers' fixtures write it, is the
	// Viewer's own when its rest_id matches.
	t.Run("no __typename", func(t *testing.T) {
		me := validateWithProfile(t, "42", profileBody(`{"data":{"user":{"result":{"rest_id":"42","legacy":{"screen_name":"untyped-handle","name":"Untyped Name"}}}}}`))
		want := User{ID: "42", ScreenName: "untyped-handle", Name: "Untyped Name"}
		if !reflect.DeepEqual(*me, want) {
			t.Fatalf("Me = %+v, want the profile %+v", *me, want)
		}
	})
}

// A missing profile leaves Me with the Viewer's ID only: the lookup fails,
// its result is empty or has no rest_id, or it doesn't decode.
func TestValidateSessionMissingProfileKeepsViewerIDOnly(t *testing.T) {
	cases := []struct {
		name    string
		profile func() (*http.Response, error)
	}{
		{"transport error", func() (*http.Response, error) { return nil, errors.New("offline") }},
		{"HTTP 503", func() (*http.Response, error) { return jsonResponse(http.StatusServiceUnavailable, `unavailable`), nil }},
		{"GraphQL error", profileBody(`{"errors":[{"message":"Internal error"}]}`)},
		{"empty data", profileBody(`{"data":{}}`)},
		{"no result", profileBody(`{"data":{"user":{}}}`)},
		{"null result", profileBody(`{"data":{"user":{"result":null}}}`)},
		{"empty result", profileBody(`{"data":{"user":{"result":{}}}}`)},
		{"untyped result without rest_id", profileBody(`{"data":{"user":{"result":{"legacy":{"screen_name":"untyped-handle"}}}}}`)},
		{"malformed body", profileBody(`{"data":{"user":`)},
		{"malformed result", profileBody(`{"data":{"user":{"result":"not a user"}}}`)},
		{"malformed rest_id", profileBody(`{"data":{"user":{"result":{"__typename":"User","rest_id":42,"legacy":{"screen_name":"numeric-id-handle"}}}}}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			me := validateWithProfile(t, "42", tc.profile)
			wantViewerIDOnly(t, me, "42")
		})
	}
}

// A profile of another account never reaches the Viewer: Me keeps the
// Viewer's ID and takes neither the other account's ID nor its handle.
func TestValidateSessionOtherAccountProfileKeepsViewerIDOnly(t *testing.T) {
	cases := []struct{ name, body string }{
		{"other rest_id", `{"data":{"user":{"result":{"__typename":"User","rest_id":"99","core":{"screen_name":"other-account","name":"Other Account"},"legacy":{"screen_name":"other-account","followers_count":7}}}}}`},
		{"blank rest_id", `{"data":{"user":{"result":{"__typename":"User","rest_id":"","core":{"screen_name":"other-account","name":"Other Account"}}}}}`},
		{"untyped other rest_id", `{"data":{"user":{"result":{"rest_id":"99","legacy":{"screen_name":"other-account","name":"Other Account"}}}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			me := validateWithProfile(t, "42", profileBody(tc.body))
			if me.ID != "42" || me.ScreenName == "other-account" || me.Name == "Other Account" {
				t.Fatalf("another account's profile reached the Viewer: %+v", *me)
			}
			wantViewerIDOnly(t, me, "42")
		})
	}
}
