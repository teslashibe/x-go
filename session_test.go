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

// viewerShape is one known shape of the Viewer query's own user result.
type viewerShape struct {
	name   string
	result func(viewerID string) string // the user result's JSON
	own    func(viewerID string) User   // Me when no profile is the Viewer's own
}

// viewerShapes are the Viewer user results every test runs against: the
// screen name under core (X's current place for it), under legacy (its older
// place), or the rest_id alone. Me keeps exactly the fields the Viewer
// returned when the profile isn't the Viewer's own; nothing is filled in.
var viewerShapes = []viewerShape{
	{
		"core screen_name",
		func(id string) string {
			return `{"__typename":"User","rest_id":"` + id + `","core":{"screen_name":"viewer_core","name":"Viewer Core"}}`
		},
		func(id string) User { return User{ID: id, ScreenName: "viewer_core", Name: "Viewer Core"} },
	},
	{
		"legacy screen_name",
		func(id string) string {
			return `{"__typename":"User","rest_id":"` + id + `","legacy":{"screen_name":"viewer_legacy","name":"Viewer Legacy"}}`
		},
		func(id string) User { return User{ID: id, ScreenName: "viewer_legacy", Name: "Viewer Legacy"} },
	},
	{
		"rest_id only",
		func(id string) string { return `{"rest_id":"` + id + `"}` },
		func(id string) User { return User{ID: id} },
	},
}

// eachViewerShape runs f as a subtest for every Viewer shape.
func eachViewerShape(t *testing.T, f func(t *testing.T, s viewerShape)) {
	t.Helper()
	for _, s := range viewerShapes {
		t.Run(s.name, func(t *testing.T) { f(t, s) })
	}
}

// profileBody answers the UserByRestId lookup with HTTP 200 and body.
func profileBody(body string) func() (*http.Response, error) {
	return func() (*http.Response, error) { return jsonResponse(http.StatusOK, body), nil }
}

// viewerClient answers the Viewer query with viewerResult as its user result
// and the UserByRestId lookup with profile, which must ask for viewerID. It
// returns the client and its count of profile lookups.
func viewerClient(t *testing.T, viewerResult, viewerID string, profile func() (*http.Response, error)) (*Client, *int) {
	t.Helper()
	lookups := new(int)
	c := fixtureViewerClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Viewer"):
			return jsonResponse(http.StatusOK, `{"data":{"viewer":{"user_results":{"result":`+viewerResult+`}}}}`), nil
		case strings.HasSuffix(r.URL.Path, "/UserByRestId"):
			*lookups++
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
	return c, lookups
}

// validateWithProfile runs validateSession for a Viewer with viewerResult and
// viewerID whose UserByRestId lookup answers profile, and returns Me. It fails
// the test unless validation succeeds after exactly one lookup, for viewerID.
func validateWithProfile(t *testing.T, viewerResult, viewerID string, profile func() (*http.Response, error)) *User {
	t.Helper()
	c, lookups := viewerClient(t, viewerResult, viewerID, profile)
	if err := c.validateSession(context.Background()); err != nil {
		t.Fatalf("validateSession: %v", err)
	}
	if *lookups != 1 {
		t.Fatalf("profile lookups = %d, want 1", *lookups)
	}
	me, err := c.Me(context.Background())
	if err != nil || me == nil {
		t.Fatalf("Me = %v, %v", me, err)
	}
	return me
}

// wantUser fails unless Me is exactly want.
func wantUser(t *testing.T, me *User, want User) {
	t.Helper()
	if !reflect.DeepEqual(*me, want) {
		t.Fatalf("Me = %+v, want %+v", *me, want)
	}
}

// An unavailable (suspended or restricted) account's profile lookup answers
// HTTP 200 with a UserUnavailable result: no request error, and valid JSON.
// Me still gives the Viewer's numeric ID, with the screen name when the
// Viewer returned one; before x-go#51 it gave "" and a nil error. An explicit
// __typename other than User decides, even with the Viewer's rest_id.
func TestValidateSessionUnavailableProfileKeepsViewerID(t *testing.T) {
	cases := []struct{ name, body string }{
		{"suspended", `{"data":{"user":{"result":{"__typename":"UserUnavailable","reason":"Suspended","message":"User is suspended"}}}}`},
		{"unavailable with fields", `{"data":{"user":{"result":{"__typename":"UserUnavailable","rest_id":"42","legacy":{"screen_name":"unavailable-handle","name":"Unavailable"}}}}}`},
		{"other non-User typename", `{"data":{"user":{"result":{"__typename":"FixtureOtherUserState","rest_id":"42","legacy":{"screen_name":"other-state-handle"}}}}}`},
	}
	eachViewerShape(t, func(t *testing.T, s viewerShape) {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				me := validateWithProfile(t, s.result("42"), "42", profileBody(tc.body))
				wantUser(t, me, s.own("42"))
			})
		}
	})
}

// The Viewer's own profile (its rest_id is the Viewer's) fills Me in full,
// whatever the Viewer query returned.
func TestValidateSessionOwnProfileFillsMe(t *testing.T) {
	// X's recorded UserByScreenName body, a User with the UserByRestId shape:
	// Me must equal what GetProfile parses from it.
	body := fixture(t, "user_by_screen_name.json")
	recorded, err := ParseUserByScreenName(body)
	if err != nil {
		t.Fatal(err)
	}
	if recorded.ID == "" || recorded.ScreenName != fixtureScreenName || recorded.Name == "" || recorded.FollowersCount == 0 || recorded.CreatedAt.IsZero() {
		t.Fatalf("fixture profile %+v is not a full profile", *recorded)
	}
	eachViewerShape(t, func(t *testing.T, s viewerShape) {
		t.Run("recorded User", func(t *testing.T) {
			me := validateWithProfile(t, s.result(recorded.ID), recorded.ID, profileBody(string(body)))
			wantUser(t, me, *recorded)
		})
		// A result without __typename, as callers' fixtures write it, is the
		// Viewer's own when its rest_id matches.
		t.Run("no __typename", func(t *testing.T) {
			me := validateWithProfile(t, s.result("42"), "42", profileBody(`{"data":{"user":{"result":{"rest_id":"42","legacy":{"screen_name":"untyped-handle","name":"Untyped Name"}}}}}`))
			wantUser(t, me, User{ID: "42", ScreenName: "untyped-handle", Name: "Untyped Name"})
		})
	})
}

// A missing profile leaves Me with the Viewer's own fields only: the lookup
// fails, its result is empty or has no rest_id, or it doesn't decode.
func TestValidateSessionMissingProfileKeepsViewerOnly(t *testing.T) {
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
	eachViewerShape(t, func(t *testing.T, s viewerShape) {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				me := validateWithProfile(t, s.result("42"), "42", tc.profile)
				wantUser(t, me, s.own("42"))
			})
		}
	})
}

// A profile of another account never reaches the Viewer: Me keeps the
// Viewer's own fields and takes neither the other account's ID nor its
// handle.
func TestValidateSessionOtherAccountProfileKeepsViewerOnly(t *testing.T) {
	cases := []struct{ name, body string }{
		{"other rest_id", `{"data":{"user":{"result":{"__typename":"User","rest_id":"99","core":{"screen_name":"other-account","name":"Other Account"},"legacy":{"screen_name":"other-account","followers_count":7}}}}}`},
		{"blank rest_id", `{"data":{"user":{"result":{"__typename":"User","rest_id":"","core":{"screen_name":"other-account","name":"Other Account"}}}}}`},
		{"untyped other rest_id", `{"data":{"user":{"result":{"rest_id":"99","legacy":{"screen_name":"other-account","name":"Other Account"}}}}}`},
	}
	eachViewerShape(t, func(t *testing.T, s viewerShape) {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				me := validateWithProfile(t, s.result("42"), "42", profileBody(tc.body))
				if me.ID != "42" || me.ScreenName == "other-account" || me.Name == "Other Account" {
					t.Fatalf("another account's profile reached the Viewer: %+v", *me)
				}
				wantUser(t, me, s.own("42"))
			})
		}
	})
}

// The Viewer's identity fails closed. A Viewer with a name but no rest_id is
// still "viewer identity missing", and a rest_id other than the session's is
// still refused: neither leaves Me a handle. A user result for another ID
// gives the Viewer none of its fields, and Viewer fields that don't decode
// leave the ID alone without failing a valid session.
func TestValidateSessionViewerIdentityFailsClosed(t *testing.T) {
	unavailable := profileBody(`{"data":{"user":{"result":{"__typename":"UserUnavailable"}}}}`)
	refused := []struct {
		name, result, sessionID, want string
	}{
		{"name only, no rest_id", `{"__typename":"User","core":{"screen_name":"name_only","name":"Name Only"},"legacy":{"screen_name":"name_only"}}`, "", "viewer identity missing"},
		{"rest_id not the session's", `{"__typename":"User","rest_id":"42","core":{"screen_name":"viewer_core"}}`, "7", "viewer identity does not match session"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			c, lookups := viewerClient(t, tc.result, "42", unavailable)
			c.restID = tc.sessionID
			err := c.validateSession(context.Background())
			if !errors.Is(err, ErrRequestFailed) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateSession = %v, want %q", err, tc.want)
			}
			if me, err := c.Me(context.Background()); me != nil || !errors.Is(err, ErrUnauthorized) || *lookups != 0 {
				t.Fatalf("refused Viewer left Me = %+v (%v) after %d lookups", me, err, *lookups)
			}
		})
	}
	t.Run("user result for another ID", func(t *testing.T) {
		data := json.RawMessage(`{"viewer":{"user_results":{"result":{"__typename":"User","rest_id":"99","core":{"screen_name":"other-account","name":"Other Account"}}}}}`)
		if me := viewerOwn(data, "42"); !reflect.DeepEqual(*me, User{ID: "42"}) {
			t.Fatalf("viewerOwn = %+v, want the ID alone", *me)
		}
	})
	t.Run("undecodable fields", func(t *testing.T) {
		me := validateWithProfile(t, `{"__typename":"User","rest_id":"42","core":{"screen_name":7},"legacy":{"screen_name":"viewer_legacy"}}`, "42", unavailable)
		wantUser(t, me, User{ID: "42"})
	})
}
