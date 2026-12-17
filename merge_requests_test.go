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

func TestMergeRequestListDetailAndActions(t *testing.T) {
	const orgPath = "/oapi/v1/codeup/organizations/org-test"
	const detailPath = orgPath + "/repositories/42/changeRequests/7"
	const bizID = "c38b4a0e6a0f4f6c9a2b7d1e3f5a8b9c"
	const otherOrg = "/oapi/v1/codeup/organizations/org-other"
	type upstreamAction struct {
		value              string
		removeSourceBranch bool
	}
	actions := make(chan upstreamAction, 8)
	var fastForward atomic.Value
	fastForward.Store("true")
	var requirementsPass atomic.Bool
	requirementsPass.Store(true)
	var versionsForbidden atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-yunxiao-token") != fixtureToken {
			t.Error("missing token on upstream request")
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /oapi/v1/platform/organizations":
			fmt.Fprint(w, `[{"id":"org-test","name":"测试组织"},{"id":"org-other","name":"另一个组织"}]`)
		case "GET " + orgPath + "/repositories":
			fmt.Fprint(w, `[{"id":42,"name":"project","nameWithNamespace":"团队 / 工程"}]`)
		case "GET " + orgPath + "/changeRequests":
			query := r.URL.Query()
			if query.Get("projectIds") != "42" {
				t.Errorf("unexpected list query %v", query)
			}
			switch {
			case query.Get("authorIds") == "" && query.Get("state") == "" && query.Get("page") == "1":
				w.Header().Set("x-next-page", "2")
				fmt.Fprint(w, `[{"localId":9,"projectId":42,"author":{"name":"苏宁","userId":"author-new"}}]`)
			case query.Get("authorIds") == "" && query.Get("state") == "" && query.Get("page") == "2":
				fmt.Fprint(w, `[{"localId":7,"projectId":42,"author":{"name":"林舟","userId":"author-billing"}},{"localId":5,"projectId":42,"author":{"name":"徐言","userId":"author-older"}}]`)
			case query.Get("authorIds") == "author-billing" && query.Get("state") == "opened" && query.Get("page") == "2":
				w.Header().Set("x-next-page", "3")
				fmt.Fprint(w, `[{"localId":7,"projectId":42,"title":"完善结算逻辑","state":"UNDER_REVIEW","author":{"name":"林舟","userId":"author-billing"},"sourceBranch":"feature/billing","targetBranch":"main"}]`)
			case query.Get("authorIds") == "no-longer-present":
				http.NotFound(w, r)
			default:
				t.Errorf("unexpected list query %v", query)
				http.Error(w, "unexpected query", http.StatusBadRequest)
			}
		case "GET " + detailPath:
			fmt.Fprintf(w, `{"localId":7,"projectId":42,"title":"完善结算逻辑","status":"TO_BE_MERGED","description":"**结算规则**\n\n<script>window.bad = true</script>","author":{"name":"林舟"},"reviewers":[{"name":"苏宁","reviewOpinionStatus":"PASS"}],"sourceBranch":"feature/billing","targetBranch":"main","supportMergeFastForwardOnly":%s,"allRequirementsPass":%t,"conflictCheckStatus":"NO_CONFLICT","webUrl":"https://codeup.aliyun.com/example/merge_requests/7"}`, fastForward.Load(), requirementsPass.Load())
		case "GET " + detailPath + "/diffs/patches":
			if versionsForbidden.Load() {
				http.Error(w, "missing permission", http.StatusForbidden)
				return
			}
			fmt.Fprint(w, `[
				{"versionNo":1,"patchSetName":"版本1","relatedMergeItemType":"MERGE_SOURCE","commitId":"aaaaaaaaaaaaaaaa"},
				{"versionNo":99,"patchSetName":"目标基线","relatedMergeItemType":"MERGE_TARGET","shortId":"bbbbbbbb"},
				{"versionNo":3,"patchSetName":"版本3","relatedMergeItemType":"MERGE_SOURCE","shortId":"cccccccc","commitId":"cccccccccccccccc","createTime":"2026-12-16T13:00:00Z"}
			]`)
		case "GET " + orgPath + "/changeRequests/" + bizID,
			"GET " + orgPath + "/changeRequests/unknown-id", "GET " + otherOrg + "/changeRequests/unknown-id":
			http.NotFound(w, r)
		case "GET " + otherOrg + "/changeRequests/" + bizID:
			fmt.Fprint(w, `{"projectId":99,"localId":8}`)
		case "GET " + otherOrg + "/repositories/99/changeRequests/8":
			fmt.Fprint(w, `{"projectId":99,"localId":8,"title":"全局 ID 对应的合并请求","status":"UNDER_REVIEW"}`)
		case "GET " + otherOrg + "/repositories/99/changeRequests/8/diffs/patches":
			fmt.Fprint(w, `[{"patchSetName":"Base","relatedMergeItemType":"MERGE_TARGET"}]`)
		case "POST " + otherOrg + "/repositories/99/changeRequests/8/comments/list":
			fmt.Fprint(w, `[]`)
		case "POST " + detailPath + "/comments/list":
			var request struct {
				State string   `json:"state"`
				IDs   []string `json:"comment_biz_id_list"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.State != "OPENED" {
				t.Errorf("unexpected comments request %+v: %v", request, err)
			}
			if len(request.IDs) > 0 {
				if len(request.IDs) != 1 || request.IDs[0] != "reply-2" {
					t.Errorf("unexpected reply IDs %v", request.IDs)
				}
				fmt.Fprint(w, `[{"comment_biz_id":"reply-2","parent_comment_biz_id":"root","content":"补充回复"}]`)
				return
			}
			fmt.Fprint(w, `[
				{"comment_biz_id":"root","resolved":true,"content":"<p>根评论</p><script>window.bad = true</script>","author":{"name":"苏宁"},"comment_time":"2026-12-16T12:00:00Z","filePath":"billing.go","line_number":42,"child_comments_list":[{"comment_biz_id":"reply-1","resolved":false,"content":"第一条回复"},"reply-2"]},
				{"comment_biz_id":"unknown","content":"状态缺失的评论"},
				{"comment_biz_id":"draft","state":"DRAFT","content":"不应显示的草稿"}
			]`)
		case "POST " + detailPath + "/review":
			var request struct{ ReviewOpinion string }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("invalid review request: %v", err)
			}
			actions <- upstreamAction{value: request.ReviewOpinion}
			fmt.Fprint(w, `{"result":true}`)
		case "POST " + detailPath + "/merge":
			var request struct {
				MergeType          string
				RemoveSourceBranch *bool
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.RemoveSourceBranch == nil {
				t.Errorf("invalid merge request: %+v, %v", request, err)
				http.Error(w, "invalid merge request", http.StatusBadRequest)
				return
			}
			actions <- upstreamAction{value: request.MergeType, removeSourceBranch: *request.RemoveSourceBranch}
			fmt.Fprint(w, `{"localId":7,"projectId":42,"status":"MERGED","mergedRevision":"def0a1"}`)
		default:
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	store, err := openSettings(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.save(fixtureToken); err != nil {
		t.Fatal(err)
	}
	app := newApplication("local-test-password", false, store, newYunxiaoClient(upstream.URL))
	handler := app.routes()
	const origin = "http://tickets.example"
	login := httptest.NewRecorder()
	app.auth.setSession(login, httptest.NewRequest(http.MethodGet, origin, nil))
	cookie := login.Result().Cookies()[0]
	request := func(method, path string, form url.Values, from string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		req.AddCookie(cookie)
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", from)
		}
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		return result
	}
	const filter = "?org=org-test&repo=42&state=opened&author=author-billing&page=2"
	const detail = mergeRequestsPath + "/7"
	list := request(http.MethodGet, mergeRequestsPath+filter, nil, origin)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "完善结算逻辑") || !strings.Contains(list.Body.String(), "下一页") {
		t.Fatalf("list returned %d, expected merge request and pagination", list.Code)
	}
	for _, want := range []string{
		`value="author-billing" data-search="author-billing" selected>林舟`,
		`value="author-older" data-search="author-older" >徐言`,
		`name="author" value="author-billing"`,
		`/merge-requests?author=author-billing&amp;org=org-test&amp;page=3&amp;repo=42&amp;state=opened`,
	} {
		if !strings.Contains(list.Body.String(), want) {
			t.Errorf("list missing %q", want)
		}
	}
	empty := request(http.MethodGet, mergeRequestsPath+"?org=org-test&repo=42&author=no-longer-present", nil, origin)
	if empty.Code != http.StatusOK || !strings.Contains(empty.Body.String(), "没有符合条件的合并请求。") {
		t.Fatalf("unknown author returned HTTP %d, expected empty results", empty.Code)
	}
	for _, id := range []string{"7", "!7"} {
		opened := request(http.MethodGet, mergeRequestsPath+filter+"&id="+url.QueryEscape(id), nil, origin)
		location, err := url.Parse(opened.Header().Get("Location"))
		if opened.Code != http.StatusSeeOther || err != nil || location.Path != detail ||
			location.Query().Get("repo") != "42" || location.Query().Get("page") != "2" || location.Query().Get("author") != "author-billing" {
			t.Fatalf("open %q returned HTTP %d and location %s", id, opened.Code, opened.Header().Get("Location"))
		}
	}
	for _, query := range []string{"?id=" + bizID, filter + "&id=" + bizID} {
		opened := request(http.MethodGet, mergeRequestsPath+query, nil, origin)
		location := opened.Header().Get("Location")
		if opened.Code != http.StatusSeeOther || location != "/merge-requests/8?org=org-other&repo=99" {
			t.Fatalf("open by global ID returned HTTP %d and location %s", opened.Code, location)
		}
		result := request(http.MethodGet, location, nil, origin)
		if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), "全局 ID 对应的合并请求") ||
			!strings.Contains(result.Body.String(), "暂无版本记录。") {
			t.Fatalf("global ID detail returned HTTP %d", result.Code)
		}
	}
	for _, check := range []struct {
		query   string
		status  int
		message string
	}{
		{"?id=%217", http.StatusBadRequest, "请先选择代码仓库"},
		{"?id=..%2F7", http.StatusBadRequest, "请输入 MR 编号或云效全局 ID"},
		{"?id=unknown-id", http.StatusNotFound, "在可访问的组织中找不到这个 MR"},
	} {
		result := request(http.MethodGet, mergeRequestsPath+check.query, nil, origin)
		if result.Code != check.status || !strings.Contains(result.Body.String(), check.message) {
			t.Fatalf("lookup %s returned HTTP %d, want %d with %q", check.query, result.Code, check.status, check.message)
		}
	}
	item := request(http.MethodGet, detail+filter, nil, origin)
	if item.Code != http.StatusOK {
		t.Fatalf("detail returned %d: %s", item.Code, item.Body.String())
	}
	body := item.Body.String()
	for _, want := range []string{"<strong>结算规则</strong>", "根评论", "第一条回复", "补充回复", "billing.go:42", "2026-12-16 12:00:00 UTC", "已通过", "当前支持快进合并", "合并后删除源分支", `value="ff-only">Fast-forward-only 合并`, `/merge-requests?author=author-billing&amp;org=org-test&amp;page=2&amp;repo=42&amp;state=opened`} {
		if !strings.Contains(body, want) {
			t.Errorf("detail missing %q", want)
		}
	}
	for _, check := range []struct {
		badge string
		count int
	}{
		{`data-status="resolved">已解决</span>`, 2},
		{`data-status="unresolved">未解决</span>`, 1},
		{`data-status="unknown">状态未知</span>`, 1},
	} {
		if count := strings.Count(body, check.badge); count != check.count {
			t.Errorf("detail has %d occurrences of %q, want %d", count, check.badge, check.count)
		}
	}
	if strings.Contains(body, "window.bad") || strings.Contains(body, "不应显示的草稿") {
		t.Error("detail rendered unsafe HTML or a draft")
	}
	if strings.Contains(body, "重新检查快进合并") {
		t.Error("detail still requires a manual fast-forward check")
	}
	for _, want := range []string{"共 2 个源分支版本", "版本3", "cccccccc", "2026-12-16 13:00:00 UTC", "版本1", "aaaaaaaa", `href="#mr-versions"`, `href="#main-content"`} {
		if !strings.Contains(body, want) {
			t.Errorf("version area missing %q", want)
		}
	}
	if strings.Contains(body, "目标基线") || strings.Index(body, "版本3") > strings.Index(body, "版本1") {
		t.Error("source versions should be newest first and exclude target versions")
	}
	versionsForbidden.Store(true)
	unavailable := request(http.MethodGet, detail+filter, nil, origin)
	if unavailable.Code != http.StatusOK || !strings.Contains(unavailable.Body.String(), "无法读取版本记录") || !strings.Contains(unavailable.Body.String(), "根评论") {
		t.Fatal("a version API failure should leave the detail and comments available")
	}
	versionsForbidden.Store(false)
	checkAction := func(route string, form url.Values, want upstreamAction) {
		t.Helper()
		res := request(http.MethodPost, detail+route+filter, form, origin)
		if res.Code != http.StatusSeeOther || !strings.HasPrefix(res.Header().Get("Location"), detail+"?") {
			t.Fatalf("action returned %d and location %q: %s", res.Code, res.Header().Get("Location"), res.Body.String())
		}
		select {
		case got := <-actions:
			if got != want {
				t.Errorf("action sent %+v, want %+v", got, want)
			}
		default:
			t.Error("action did not reach Codeup")
		}
	}
	checkAction("/review", url.Values{"decision": {"pass"}}, upstreamAction{value: "PASS"})
	checkAction("/review", url.Values{"decision": {"reject"}}, upstreamAction{value: "NOT_PASS"})
	for _, method := range []string{"no-fast-forward", "squash", "rebase", "ff-only"} {
		checkAction("/merge", url.Values{"method": {method}}, upstreamAction{value: method})
	}
	checkAction("/merge", url.Values{"method": {"squash"}, "removeSourceBranch": {"true"}}, upstreamAction{value: "squash", removeSourceBranch: true})
	for _, check := range []struct{ value, message string }{
		{"false", "当前不支持快进合并。"},
		{"null", "云效未返回快进合并状态。"},
	} {
		fastForward.Store(check.value)
		blocked := request(http.MethodPost, detail+"/merge"+filter, url.Values{"method": {"ff-only"}, "removeSourceBranch": {"true"}}, origin)
		if blocked.Code != http.StatusConflict || !strings.Contains(blocked.Body.String(), check.message) || len(actions) != 0 {
			t.Fatalf("fast-forward with status %s returned %d and sent %d actions", check.value, blocked.Code, len(actions))
		}
		item := request(http.MethodGet, detail+filter, nil, origin)
		if item.Code != http.StatusOK || !strings.Contains(item.Body.String(), check.message) ||
			!strings.Contains(item.Body.String(), `value="ff-only" disabled>Fast-forward-only 合并`) ||
			!strings.Contains(item.Body.String(), `value="squash">Squash 合并`) || len(actions) != 0 {
			t.Fatalf("detail with status %s returned %d or rendered the wrong merge options", check.value, item.Code)
		}
	}
	fastForward.Store("true")
	requirementsPass.Store(false)
	item = request(http.MethodGet, detail+filter, nil, origin)
	if item.Code != http.StatusOK || !strings.Contains(item.Body.String(), `value="ff-only" disabled>Fast-forward-only 合并`) ||
		!strings.Contains(item.Body.String(), `type="submit" disabled>确认合并`) {
		t.Fatal("merge checks should disable the controls while keeping fast-forward visible")
	}
	requirementsPass.Store(true)
	invalid := request(http.MethodPost, detail+"/merge"+filter, url.Values{"method": {"invalid"}}, origin)
	if invalid.Code != http.StatusBadRequest || len(actions) != 0 {
		t.Fatalf("invalid method returned %d and sent %d actions", invalid.Code, len(actions))
	}
	crossSite := request(http.MethodPost, detail+"/merge"+filter, url.Values{"method": {"squash"}}, "http://different.example")
	if crossSite.Code != http.StatusForbidden || len(actions) != 0 {
		t.Fatalf("cross-site action returned %d and sent %d actions", crossSite.Code, len(actions))
	}
}

func TestMergeRequestSourceBranchDeletion(t *testing.T) {
	const base = "/oapi/v1/codeup/organizations/org-test/repositories/"
	const mrPath = base + "42/changeRequests/7"
	const branchPath = base + "99/branches/feature%2Fbilling"
	const detailURL = "/merge-requests/7?org=org-test&repo=42"
	const deleteURL = "/merge-requests/7/delete-branch?org=org-test&repo=42"
	var branchState atomic.Value
	branchState.Store("original")
	var deletions atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := branchState.Load().(string)
		switch r.Method + " " + r.URL.EscapedPath() {
		case "GET " + mrPath:
			status := "MERGED"
			if state == "open" {
				status = "UNDER_REVIEW"
			}
			fmt.Fprintf(w, `{"projectId":42,"localId":7,"status":%q,"sourceProjectId":99,"sourceBranch":"feature/billing","targetProjectId":42,"targetBranch":"feature/billing"}`, status)
		case "POST " + mrPath + "/comments/list":
			fmt.Fprint(w, `[]`)
		case "GET " + mrPath + "/diffs/patches":
			fmt.Fprint(w, `[]`)
		case "GET " + branchPath:
			if state == "missing" {
				http.NotFound(w, r)
				return
			}
			head := "same-head"
			if state == "updated" {
				head = "new-head"
			}
			fmt.Fprintf(w, `{"name":"feature/billing","defaultBranch":%t,"protected":%t,"commit":{"id":%q}}`, state == "default", state == "protected", head)
		case "DELETE " + branchPath:
			deletions.Add(1)
			branchState.Store("missing")
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.EscapedPath())
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	store, err := openSettings(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.save(fixtureToken); err != nil {
		t.Fatal(err)
	}
	app := newApplication("local-test-password", false, store, newYunxiaoClient(upstream.URL))
	handler := app.routes()
	const origin = "http://tickets.example"
	login := httptest.NewRecorder()
	app.auth.setSession(login, httptest.NewRequest(http.MethodGet, origin, nil))
	cookie := login.Result().Cookies()[0]
	request := func(method, path, head string) *httptest.ResponseRecorder {
		form := url.Values{"head": {head}, "branch": {"main"}, "repo": {"42"}}
		req := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		req.AddCookie(cookie)
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", origin)
		}
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		return result
	}
	page := request(http.MethodGet, detailURL, "")
	for _, want := range []string{"仓库 #99", "删除源分支", "确认删除", `name="head" value="same-head"`} {
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), want) {
			t.Fatalf("detail returned %d or did not show %q", page.Code, want)
		}
	}
	for _, state := range []string{"updated", "default", "protected", "open"} {
		branchState.Store(state)
		result := request(http.MethodPost, deleteURL, "same-head")
		if result.Code != http.StatusConflict || deletions.Load() != 0 {
			t.Fatalf("delete with branch state %s returned %d and sent %d deletes", state, result.Code, deletions.Load())
		}
	}
	branchState.Store("original")
	result := request(http.MethodPost, deleteURL, "same-head")
	if result.Code != http.StatusSeeOther || deletions.Load() != 1 {
		t.Fatalf("delete returned %d and sent %d deletes", result.Code, deletions.Load())
	}
	page = request(http.MethodGet, result.Header().Get("Location"), "")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "已删除源分支。") || strings.Contains(page.Body.String(), "确认删除") {
		t.Fatalf("detail after deletion returned %d or showed the wrong branch state", page.Code)
	}
	result = request(http.MethodPost, deleteURL, "same-head")
	if result.Code != http.StatusNotFound || deletions.Load() != 1 {
		t.Fatalf("repeat deletion returned %d and sent %d deletes", result.Code, deletions.Load())
	}
}
