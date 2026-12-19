package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestResolveMergeRequestComment(t *testing.T) {
	const detailPath = "/oapi/v1/codeup/organizations/org-test/repositories/42/changeRequests/7"
	var resolved atomic.Bool
	var writes atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-yunxiao-token") != fixtureToken {
			t.Error("missing upstream token")
		}
		switch r.Method + " " + r.URL.Path {
		case "PUT " + detailPath + "/comments/reply":
			var body map[string]bool
			err := json.NewDecoder(r.Body).Decode(&body)
			value, present := body["resolved"]
			if err != nil || len(body) != 1 || !present {
				t.Errorf("expected only an explicit resolved field: %v (%v)", body, err)
			}
			writes.Add(1)
			resolved.Store(value)
			fmt.Fprint(w, `{"result":true}`)
		case "PUT " + detailPath + "/comments/rejected":
			fmt.Fprint(w, `{"result":false}`)
		case "PUT " + detailPath + "/comments/forbidden":
			w.WriteHeader(http.StatusForbidden)
		case "GET " + detailPath:
			count := 2
			if resolved.Load() {
				count--
			}
			fmt.Fprintf(w, `{"localId":7,"projectId":42,"status":"UNDER_REVIEW","unResolvedCommentCount":%d}`, count)
		case "GET " + detailPath + "/diffs/patches":
			fmt.Fprint(w, `[]`)
		case "POST " + detailPath + "/comments/list":
			fmt.Fprintf(w, `[{"comment_biz_id":"root","resolved":false,"content":"顶层评论","child_comments_list":[{"comment_biz_id":"reply","resolved":%t,"content":"一级回复","child_comments_list":[{"comment_biz_id":"nested","content":"二级回复"}]}]}]`, resolved.Load())
		default:
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	store, err := openSettings(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.save(fixtureToken); err != nil {
		t.Fatal(err)
	}
	app := newApplication("local-test-password", false, store, newYunxiaoClient(upstream.URL))
	routes := app.routes()
	const origin = "http://tickets.example"
	const scope = "?org=org-test&repo=42&state=opened&page=2"
	const detail = "/merge-requests/7"
	session := httptest.NewRecorder()
	app.auth.setSession(session, httptest.NewRequest(http.MethodGet, origin, nil))
	cookie := session.Result().Cookies()[0]
	submit := func(id, state, accept, from string) *httptest.ResponseRecorder {
		form := url.Values{"comment": {id}, "resolved": {state}}
		r := httptest.NewRequest(http.MethodPost, origin+detail+"/resolve-comment"+scope, strings.NewReader(form.Encode()))
		r.Header.Set("Accept", accept)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", from)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		return w
	}
	response := submit("reply", "true", "application/json", origin)
	if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != `{"unresolvedCount":1}` || !resolved.Load() {
		t.Fatalf("resolve returned %d: %s", response.Code, response.Body.String())
	}
	get := httptest.NewRequest(http.MethodGet, origin+detail+scope, nil)
	get.AddCookie(cookie)
	detailPage := httptest.NewRecorder()
	routes.ServeHTTP(detailPage, get)
	page := detailPage.Body.String()
	if detailPage.Code != http.StatusOK || strings.Count(page, `data-status="resolved">已解决</span>`) != 2 ||
		strings.Count(page, `<details class="mr-comment-replies" open>`) != 1 || strings.Count(page, `<details class="mr-comment-replies">`) != 1 {
		t.Fatal("updated state, inherited state, or default nesting is missing after reload")
	}
	if !strings.Contains(detailPage.Header().Get("Content-Security-Policy"), "connect-src 'self'") {
		t.Fatal("detail page must allow the same-origin comment update request")
	}
	response = submit("reply", "false", "text/html", origin)
	location, err := url.Parse(response.Header().Get("Location"))
	if response.Code != http.StatusSeeOther || resolved.Load() || err != nil || location.Path != detail || location.Fragment != "mr-discussion" || location.Query().Get("page") != "2" {
		t.Fatalf("reopen returned %d, location %q, resolved %t", response.Code, response.Header().Get("Location"), resolved.Load())
	}
	for _, check := range []struct {
		id, state, from string
		status          int
	}{
		{"reply", "", origin, http.StatusBadRequest},
		{"../reply", "true", origin, http.StatusBadRequest},
		{"reply", "true", "https://other.example", http.StatusForbidden},
		{"rejected", "true", origin, http.StatusBadGateway},
		{"forbidden", "true", origin, http.StatusForbidden},
	} {
		if response := submit(check.id, check.state, "application/json", check.from); response.Code != check.status {
			t.Errorf("%s (%s): got HTTP %d, want %d", check.id, check.state, response.Code, check.status)
		}
	}
	if writes.Load() != 2 || resolved.Load() {
		t.Fatal("unexpected comment state change")
	}
}
