package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureNumber = "DEMO-CORE-24"
const fixtureToken = "pt_test_token"

func mockYunxiao(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-yunxiao-token") != fixtureToken {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /oapi/v1/platform/organizations":
			switch r.URL.Query().Get("page") {
			case "1":
				w.Header().Set("x-next-page", "2")
				fmt.Fprint(w, `[{"id":"org-other","name":"另一组织"}]`)
			case "2":
				fmt.Fprint(w, `[{"id":"org-test","name":"测试组织"}]`)
			default:
				t.Errorf("unexpected organizations page: %s", r.URL.RawQuery)
			}
		case "POST /oapi/v1/projex/organizations/org-test/projects:search":
			var body struct {
				Page int
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode project search: %v", err)
			}
			if body.Page == 1 {
				w.Header().Set("x-next-page", "2")
				fmt.Fprint(w, `[{"id":"other","name":"演示项目","customCode":"DEMO"}]`)
				return
			}
			if body.Page != 2 {
				t.Errorf("requested project page %d beyond the last page", body.Page)
				http.Error(w, "unexpected page", http.StatusBadRequest)
				return
			}
			w.Header().Set("x-total-pages", "2")
			w.Header().Set("x-next-page", "3")
			fmt.Fprint(w, `[{"id":"proj-1","name":"核心平台","customCode":"DEMO-CORE"}]`)
		case "POST /oapi/v1/projex/organizations/org-other/projects:search":
			fmt.Fprint(w, `[{"id":"proj-2","name":"外部项目","customCode":"EXT"}]`)
		case "POST /oapi/v1/projex/organizations/org-test/workitems:search":
			var body struct {
				SpaceID    string
				Category   string
				Conditions string
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode work item search: %v", err)
			}
			if body.SpaceID != "proj-1" || body.Category != "Req,Task,Bug" {
				t.Errorf("unexpected search fields: %+v", body)
			}
			var filters struct {
				ConditionGroups [][]struct {
					FieldIdentifier string
					Value           []string
				}
			}
			if err := json.Unmarshal([]byte(body.Conditions), &filters); err != nil ||
				len(filters.ConditionGroups) != 1 || len(filters.ConditionGroups[0]) != 1 ||
				filters.ConditionGroups[0][0].FieldIdentifier != "serialNumber" ||
				len(filters.ConditionGroups[0][0].Value) != 1 {
				t.Errorf("unexpected serial number filter: %s", body.Conditions)
				http.Error(w, "bad filter", http.StatusBadRequest)
				return
			}
			if filters.ConditionGroups[0][0].Value[0] != fixtureNumber {
				fmt.Fprint(w, `[{"id":"wrong","serialNumber":"DEMO-CORE-249"}]`)
				return
			}
			fmt.Fprint(w, `[{"id":"wrong","serialNumber":"DEMO-CORE-249"},{"id":"item-1","serialNumber":"DEMO-CORE-24"}]`)
		case "GET /oapi/v1/projex/organizations/org-test/workitems/item-1/relationRecords":
			switch r.URL.Query().Get("relationType") {
			case "ASSOCIATED":
				fmt.Fprint(w, `[{"resourceId":"related-1","resourceType":"WORKITEM"}]`)
			case "SUB":
				fmt.Fprint(w, `[{"resourceId":"child-1","resourceType":"Task"}]`)
			default:
				t.Error("unexpected relation type")
				http.Error(w, "unknown relation", http.StatusBadRequest)
			}
		case "GET /oapi/v1/projex/organizations/org-test/workitems/related-1":
			fmt.Fprint(w, `{"id":"related-1","serialNumber":"DEMO-CORE-25","subject":"关联需求","status":{"displayName":"进行中"},"assignedTo":{"name":"张三"}}`)
		case "GET /oapi/v1/projex/organizations/org-test/workitems/child-1":
			fmt.Fprint(w, `{"id":"child-1","serialNumber":"DEMO-CORE-26","subject":"子任务标题","status":{"displayName":"待处理"}}`)
		case "GET /oapi/v1/projex/organizations/org-test/workitems/item-1":
			fmt.Fprint(w, `{
				"id": "item-1",
				"serialNumber": "DEMO-CORE-24",
				"subject": "工作项页面支持显示自定义字段",
				"categoryId": "Req",
				"status": {"id":"s-1","name":"DOING","displayName":"进行中"},
				"assignedTo": {"name":"林舟"},
				"creator": {"name":"苏宁"},
				"space": {"name":"核心平台"},
				"sprint": {"name":"迭代 12"},
				"labels": [{"name":"产品优化"}],
				"gmtCreate": "2026-12-08T09:30:00+08:00",
				"gmtModified": "2026-12-08T10:15:00+08:00",
				"customFieldValues": [{"fieldName":"发布批次","values":[{"displayValue":"十二月"}]}],
				"formatType":"RICHTEXT",
				"description":"<p>在工作项详情中展示 <strong>自定义字段</strong>。</p><ul><li>支持多个值</li><li>保留原始数据</li></ul><script>window.invalid = true</script>"
			}`)
		default:
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestLANLoginPagePreservesFormOrigin(t *testing.T) {
	app := newApplication("local-test-password", false, nil, nil)
	page := httptest.NewRecorder()
	app.routes().ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://192.168.1.10:8080/login", nil))
	if page.Code != http.StatusOK || page.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatalf("LAN login page returned HTTP %d with Referrer-Policy %q", page.Code, page.Header().Get("Referrer-Policy"))
	}
}

func TestAuthenticatedLookupAndSettings(t *testing.T) {
	dir := t.TempDir()
	store, err := openSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	upstream := mockYunxiao(t)
	app := newApplication("local-test-password", true, store, newYunxiaoClient(upstream.URL))
	handler := app.routes()
	var session *http.Cookie
	request := func(method, path string, form url.Values, origin string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://tickets.example"+path, strings.NewReader(form.Encode()))
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if session != nil {
			req.AddCookie(session)
		}
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		return result
	}
	assertResponse := func(w *httptest.ResponseRecorder, status int, text string) {
		t.Helper()
		if w.Code != status || !strings.Contains(w.Body.String(), text) {
			t.Fatalf("status = %d, want %d with %q, response %q", w.Code, status, text, w.Body.String())
		}
	}

	assertResponse(request(http.MethodGet, "/settings", nil, ""), http.StatusSeeOther, "/login")
	login := request(http.MethodPost, "/login", url.Values{
		"password": {"local-test-password"},
	}, "https://tickets.example")
	if login.Code != http.StatusSeeOther || len(login.Result().Cookies()) != 1 {
		t.Fatalf("unexpected login response: HTTP %d", login.Code)
	}
	assertResponse(request(http.MethodPost, "/login", url.Values{
		"username": {"ignored"}, "password": {"wrong-password"},
	}, "https://tickets.example"), http.StatusUnauthorized, "访问密码有误")
	session = login.Result().Cookies()[0]
	if !session.Secure || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Fatal("missing session cookie attributes")
	}
	assertResponse(request(http.MethodGet, "/", nil, ""), http.StatusOK, "请先配置")
	settingsForm := url.Values{"token": {fixtureToken}}
	assertResponse(request(http.MethodPost, "/settings", settingsForm, "https://elsewhere.example"), http.StatusForbidden, "")
	if saved := request(http.MethodPost, "/settings", settingsForm, "https://tickets.example"); saved.Code != http.StatusSeeOther {
		t.Fatalf("settings save returned HTTP %d", saved.Code)
	}
	if saved := request(http.MethodPost, "/settings", nil, ""); saved.Code != http.StatusSeeOther {
		t.Fatalf("settings save with retained token returned HTTP %d", saved.Code)
	}
	view := request(http.MethodGet, "/settings", nil, "")
	assertResponse(view, http.StatusOK, "留空继续使用已保存的令牌")
	if strings.Contains(view.Body.String(), fixtureToken) {
		t.Fatal("stored token appeared in the settings page")
	}
	reopened, err := openSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg := reopened.get(); cfg.Token != fixtureToken {
		t.Fatal("settings did not survive reopening")
	}
	info, err := os.Stat(filepath.Join(dir, "yunxiao.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("settings file permissions = %o", info.Mode().Perm())
	}

	chooser := request(http.MethodGet, "/", nil, "")
	for _, name := range []string{"测试组织", "另一组织"} {
		assertResponse(chooser, http.StatusOK, name)
	}
	if strings.Contains(chooser.Body.String(), "data-search-form") {
		t.Fatal("work item search was shown before an organization was chosen")
	}
	assertResponse(request(http.MethodGet, "/?org=unlisted", nil, ""), http.StatusBadRequest, "请重新选择")
	assertResponse(request(http.MethodPost, "/settings", url.Values{"token": {"pt_invalid"}}, ""), http.StatusBadGateway, "无法读取组织列表")
	if store.get().Token != fixtureToken {
		t.Fatal("invalid replacement token displaced the saved token")
	}

	projects := request(http.MethodGet, "/?org=org-test&number=24", nil, "")
	for _, name := range []string{"核心平台（DEMO-CORE）", "演示项目（DEMO）"} {
		assertResponse(projects, http.StatusOK, name)
	}
	if strings.Contains(projects.Body.String(), "data-search-form") {
		t.Fatal("work item search was shown before a project was chosen")
	}
	assertResponse(request(http.MethodGet, "/?org=org-other&project=proj-1&number=24", nil, ""), http.StatusBadRequest, "项目不在所选组织")
	assertResponse(request(http.MethodGet, "/?org=org-test&project=proj-1&number=DEMO-24", nil, ""), http.StatusBadRequest, "编号前缀与当前项目不符")
	assertResponse(request(http.MethodGet, "/?org=org-test&project=proj-1&number=24", nil, ""), http.StatusOK, "工作项页面支持显示自定义字段")

	assertResponse(request(http.MethodGet, "/?org=org-test&project=proj-1&number=DEMO-CORE-2", nil, ""), http.StatusNotFound, "找不到这个工作项")
	assertResponse(request(http.MethodGet, "/?org=org-test&project=proj-1&number=invalid", nil, ""), http.StatusBadRequest, "请输入数字编号")
	result := request(http.MethodGet, "/?org=org-test&project=proj-1&number=+demo-core-24+", nil, "")
	for _, content := range []string{"DEMO-CORE-24", "进行中", "林舟", "发布批次", "<strong>自定义字段</strong>", "关联需求", "子任务标题", "DEMO-CORE-25", "DEMO-CORE-26"} {
		assertResponse(result, http.StatusOK, content)
	}
	if strings.Contains(result.Body.String(), "<script>") || strings.Contains(result.Body.String(), fixtureToken) {
		t.Fatal("unsanitized markup or token appeared in detail page")
	}
	assertResponse(request(http.MethodPost, "/logout", nil, ""), http.StatusSeeOther, "")
	assertResponse(request(http.MethodGet, "/", nil, ""), http.StatusSeeOther, "/login")
}
