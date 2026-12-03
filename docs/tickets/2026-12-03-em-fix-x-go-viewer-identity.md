# Fix: x-go keeps the Viewer's numeric ID when profile enrichment is unavailable

A fix job from platform-smore, scoped on 2026-12-03 21:55Z from em-smore's assignment (21:47Z) of teslashibe/x-go#51, handed off by x-jetfuel-connect-20261202 (/data/camp/operations/handoff/x-go-51-viewer-identity.md); Brendan authorized fixing and releasing it, and the supervisor directed it through its own root with no objection window; filed as teslashibe/x-go#52 with #51

## Summary and proposed settings

`validateSession` (session.go) reads the Viewer's `rest_id`, then fetches the optional `UserByRestId` profile. For an unavailable or suspended account that lookup answers HTTP 200 with `__typename: UserUnavailable`: no error, valid JSON, so neither fallback runs, and `toUser` builds a User with `ID: ""`. `Me()` then returns a blank ID with a nil error, which S'more's `viewerIdentity` treats as unauthorized. Reproduced offline at v1.18.0 (smore-agents' pin) and main 39fdc38. This job keeps the Viewer's own ID whenever the profile is unavailable, empty or someone else's, with four regression tests, as an x-go PR whose head commit x-jetfuel-connect-20261202 pins for a local integration run first; only after the supervisor's integration passes does it merge and tag a release

| Setting | Proposed | Reason |
|---|---|---|
| Root name | `em-fix-x-go-viewer-identity` | One library fix and its release |
| Owner | `teslashibe` | Brendan, platform-smore's owner |
| Runner | camp (`capybara-0`) | |
| Board | `engineering` | |
| Harness | `claude` | |
| Profile | `trifetch` | Account load at 21:30Z (relay fix-slots view), counting this pass's jobs: Trifetch 3 running jobs, week 1%, five-hour 6%; brendan-smore 6 jobs, week 84%, five-hour 46%; agent-1@trifetch.ai, cate.rung@gmail.com and brendan@evaeverywhere.ai unavailable. Fewest jobs among eligible seats |
| Fallback | `brendan-smore` | The other eligible seat |
| Model | `claude-opus-5-5` | The connector's fix model |
| Effort | xhigh | Brendan, 2026-12-02: fix jobs run at xhigh |
| Ultracode | off | |
| Allowed tools | `Read,Glob,Grep,Edit,Write,Bash,Agent,Task,Skill,TaskOutput` | Org default |
| MCP servers | None | |
| Repos and workspace | `teslashibe/x-go`, `/data/workspaces/em-fix-x-go-viewer-identity` | |
| Delivery stage | PR pushed and its head sha given to x-jetfuel-connect-20261202 first; merged through the release helper only after the supervisor's local integration passes; then the merge commit tagged as the next x-go release (lightweight, like v1.18.6), and the tag given to x-jetfuel-connect-20261202 | |
| Host-level steps | None for this job; the local integration run is the supervisor's (x-jetfuel's step 3) | |

Settings confirmed by platform-smore under D6 on 2026-12-03

## Why

- x-jetfuel-connect-20261202, 2026-12-03 21:50Z (handoff): smore-agents#1411 (epic #1409) needs the Viewer's numeric ID after sign-in; x-go drops it when the profile lookup answers UserUnavailable.
- The supervisor, 2026-12-03 21:46Z and 21:48Z: through its own root, no objection window; the delivery order below.
- em-smore, 2026-12-03 21:47Z: root em-fix-x-go-viewer-identity, owning session.go and its tests, and internal.go's toUser if needed.

## What exists

- `session.go` `validateSession`: the Viewer query's `rest_id`, then `c.graphqlGET(ctx, "UserByRestId", …)`, then `toUser`, cached for `Me()`.
- `internal.go` `toUser(o userObj) User`.
- Test helpers: `fixtureViewerClient`, `roundTripFunc`, `jsonResponse` in `login_contract_test.go` and `media_test.go`.
- The probe that reproduced it is quoted in x-go#51's body.
- Releases are lightweight tags on merge commits (newest v1.18.6 at 39fdc383).

## Goal

`Me()` returns the authenticated Viewer's numeric ID whenever the Viewer query gave one, with the profile's fields only when the profile is the Viewer's own. Anyone can tell from the four tests and from x-jetfuel's Settings run showing a verified numeric ID

## Decomposed tickets

### Epic: x-go keeps the Viewer's numeric ID (teslashibe/x-go#52)

Tracks the fix and its release; done when #51 is merged and tagged, and the tag is given to x-jetfuel-connect-20261202

### 1. validateSession keeps the Viewer's numeric ID when the profile is unavailable, empty or another account's (#51)

#### Goal

The profile is used only when its `__typename` is a user, its `rest_id` is non-empty and equals the Viewer's; otherwise `Me()` is `&User{ID: viewerID}`; another profile's ID or handle never reaches the Viewer

#### User stories

- As S'more, I want an X connection's Viewer ID even when X won't show the profile, so that a connected account is recognised.

#### Acceptance criteria

- [ ] `validateSession` keeps `viewerID` and uses the `UserByRestId` profile only when `__typename` is a user type, `rest_id` is non-empty and `rest_id == viewerID`; otherwise caches `&User{ID: viewerID}`
- [ ] If the Viewer query already carries profile fields, they are used only after checking they are the Viewer's own (the response contract stated in the PR)
- [ ] Tests (with the existing fixture helpers): (1) Viewer `rest_id` 42 and profile 200 `UserUnavailable` give `Me()` ID 42 (fails on main: blank ID, nil error); (2) a matching profile gives the full profile; (3) a missing profile (an error, an empty result, malformed JSON) gives the ID only; (4) a profile with another `rest_id` gives the Viewer ID only, never the other ID or handle
- [ ] The PR branch pushed to teslashibe/x-go and its head commit sha given to x-jetfuel-connect-20261202 (through platform-smore) before any merge
- [ ] After the supervisor's local integration passes (x-jetfuel reports it): merged with `node /data/camp/delivery-client/deliver.mjs check --dir <checkout> --pr <n> --merge`, the merge commit tagged as the next patch release (v1.18.7 unless a newer tag exists), and the tag given to x-jetfuel-connect-20261202 (through platform-smore)

#### File tree and naming

```
x-go/
├── session.go        (changed)
├── session_test.go   (new: the four tests)
└── internal.go       (only if toUser needs a change)
```

#### Tech spec

The handoff file holds the defect, the spec and the delivery order; S'more compares ExpectedUsername when ExpectedUserID is absent, and a Viewer with no verified handle may still end "identity details unavailable": that is correct, and no handle is filled from elsewhere

## Ship order

| Step | Issue | Depends on | Can run beside | Ships via |
|---|---|---|---|---|
| 1 | #51 validateSession keeps the Viewer's numeric ID when the profile is unavailable, empty or another account's | the supervisor's local integration, before the merge | | PR by em-fix-x-go-viewer-identity |

## Decisions

| # | Question | Suggestion | Reason |
|---|---|---|---|
| D1 | Merge and tag at once, and let #1411 pin the tag? | No | The supervisor's order: a pushed PR commit's pseudo-version is tested in a local integration first; only a passing change is released |
| D2 | Fill a missing handle from the submitted username? | No | The handoff: never attach an identity detail the Viewer didn't give |

## Out of scope

- smore-agents' go.mod bump (x-jetfuel-connect-20261202, on #1411's branch)
- Why X refuses a suspended account's sign-in before the password
