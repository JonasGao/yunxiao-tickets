package main

import (
	"cmp"
	"html/template"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const mergeRequestsPath = "/merge-requests"

var codeupIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type mrOption struct {
	Value string
	Label string
}

var mrStates = []mrOption{
	{"", "全部状态"},
	{"opened", "进行中"},
	{"merged", "已合并"},
	{"closed", "已关闭"},
}

type mergeRequestsPage struct {
	Repositories []codeupRepository
	RepositoryID string
	State        string
	States       []mrOption
	AuthorID     string
	Authors      []mrOption
	AuthorNotice string
	Page         int
	PreviousURL  string
	NextURL      string
	BackURL      string
	LookupID     string
	Notice       string
	Requests     []mergeRequestSummary
	Detail       *mergeRequestView
}

type mergeRequestSummary struct {
	Number       int64
	Title        string
	Author       string
	SourceBranch string
	TargetBranch string
	Updated      string
	State        string
	StateLabel   string
	URL          string
}

type mergeRequestView struct {
	mergeRequestSummary
	WebURL            string
	Open              bool
	Description       template.HTML
	Fields            []field
	Versions          []mrVersionView
	VersionError      string
	Comments          []*mrCommentView
	CommentError      string
	ReviewURL         string
	MergeURL          string
	MergeMethods      []mrOption
	MergeHint         string
	CanFastForward    bool
	FastForwardStatus string
	Reviewers         []mrReviewerView
	Branch            *mergeRequestBranchView
}

type mergeRequestBranchView struct {
	Repository string
	Head       string
	Message    string
	DeleteURL  string
}

type mrReviewerView struct {
	Name    string
	Opinion string
	State   string
}

type mrVersionView struct {
	Number   int64
	Name     string
	ShortID  string
	CommitID string
	Created  string
}

func makeMRVersions(patches []codeupPatchSet) []mrVersionView {
	var versions []mrVersionView
	for _, patch := range patches {
		if patch.Type != "MERGE_SOURCE" {
			continue
		}
		name := patch.Name
		if name == "" {
			name = "版本 " + strconv.FormatInt(patch.Number, 10)
		}
		shortID := firstNonEmpty(patch.ShortID, patch.CommitID[:min(len(patch.CommitID), 8)])
		versions = append(versions, mrVersionView{
			Number: patch.Number, Name: name, ShortID: shortID, CommitID: patch.CommitID, Created: displayTime(patch.Created),
		})
	}
	slices.SortStableFunc(versions, func(a, b mrVersionView) int { return cmp.Compare(b.Number, a.Number) })
	return versions
}

type mrCommentView struct {
	Author             string
	Created            string
	Context            string
	Content            template.HTML
	Resolution         string
	ExplicitResolution bool
	ID                 string
	ResolveURL         string
	ParentAuthor       string
	Depth              int
	ReplyCount         int
	Replies            []*mrCommentView
}

type mrSelection struct {
	org    string
	repo   string
	state  string
	author string
	page   int
}

func (s mrSelection) url(suffix string, result string) string {
	query := url.Values{"org": {s.org}, "repo": {s.repo}}
	if s.state != "" {
		query.Set("state", s.state)
	}
	if s.author != "" {
		query.Set("author", s.author)
	}
	if s.page > 1 {
		query.Set("page", strconv.Itoa(s.page))
	}
	if result != "" {
		query.Set("result", result)
	}
	return mergeRequestsPath + suffix + "?" + query.Encode()
}

func parseMRSelection(query url.Values) (mrSelection, bool) {
	selection := mrSelection{org: query.Get("org"), repo: query.Get("repo"), state: query.Get("state"), author: query.Get("author"), page: 1}
	if selection.org != "" && !codeupIDPattern.MatchString(selection.org) {
		return selection, false
	}
	if selection.repo != "" && (selection.org == "" || !positiveMRID(selection.repo)) {
		return selection, false
	}
	if selection.author != "" && (selection.repo == "" || !codeupIDPattern.MatchString(selection.author)) {
		return selection, false
	}
	if page := query.Get("page"); page != "" {
		parsed, err := strconv.ParseInt(page, 10, 32)
		if err != nil || parsed < 1 {
			return selection, false
		}
		selection.page = int(parsed)
	}
	for _, state := range mrStates {
		if selection.state == state.Value {
			return selection, true
		}
	}
	return selection, false
}

func mrAuthorOptions(history []codeupUser, requests []codeupRequestSummary, selection mrSelection) []mrOption {
	names := make(map[string]string)
	for _, author := range history {
		names[author.UserID] = author.displayName()
	}
	for _, request := range requests {
		if strconv.FormatInt(request.ProjectID, 10) == selection.repo && codeupIDPattern.MatchString(request.Author.UserID) {
			names[request.Author.UserID] = request.Author.displayName()
		}
	}
	if selection.author != "" && names[selection.author] == "" {
		names[selection.author] = selection.author
	}
	nameCounts := make(map[string]int)
	for _, name := range names {
		nameCounts[name]++
	}
	options := make([]mrOption, 0, len(names))
	for id, name := range names {
		if nameCounts[name] > 1 {
			name += "（" + id + "）"
		}
		options = append(options, mrOption{Value: id, Label: name})
	}
	slices.SortFunc(options, func(a, b mrOption) int { return strings.Compare(a.Label, b.Label) })
	return options
}

func positiveMRID(id string) bool {
	value, err := strconv.ParseInt(id, 10, 64)
	return err == nil && value > 0 && strconv.FormatInt(value, 10) == id
}

var mrMergeMethods = []mrOption{
	{"no-fast-forward", "创建合并提交（Merge commit）"},
	{"squash", "Squash 合并"},
	{"rebase", "Rebase 合并"},
	{"ff-only", "Fast-forward-only 合并"},
}

func mrState(state string) (value, label string) {
	switch state {
	case "UNDER_DEV":
		return "opened", "开发中"
	case "UNDER_REVIEW":
		return "opened", "评审中"
	case "TO_BE_MERGED":
		return "opened", "待合并"
	case "MERGED":
		return "merged", "已合并"
	case "CLOSED":
		return "closed", "已关闭"
	default:
		return "", firstNonEmpty(state, "状态未知")
	}
}

func mrSummary(info codeupRequestInfo, state, updated string, selection mrSelection) mergeRequestSummary {
	value, label := mrState(state)
	number := strconv.FormatInt(info.LocalID, 10)
	return mergeRequestSummary{
		Number: info.LocalID, Title: firstNonEmpty(info.Title, "未命名合并请求"), Author: info.Author.displayName(),
		SourceBranch: info.SourceBranch, TargetBranch: info.TargetBranch, Updated: updated,
		State: value, StateLabel: label, URL: selection.url("/"+number, ""),
	}
}

func mrMergeBlock(detail codeupRequestDetail) string {
	switch {
	case detail.ConflictStatus == "HAS_CONFLICT":
		return "源分支与目标分支有冲突，请在云效处理后刷新。"
	case detail.RequirementsPass != nil && !*detail.RequirementsPass:
		return "合并检查尚未全部通过，可在云效查看待处理项。"
	default:
		return ""
	}
}

var mrHTMLBlock = regexp.MustCompile(`(?i)^\s*<(?:p|div|h[1-6]|blockquote|pre|ul|ol|table)(?:[\s>])`)

func renderMRContent(content string) template.HTML {
	format := "MARKDOWN"
	if mrHTMLBlock.MatchString(content) {
		format = "RICHTEXT"
	}
	html, err := renderDescription(content, format)
	if err != nil {
		return template.HTML(template.HTMLEscapeString(content))
	}
	return html
}

func makeMergeRequestView(detail codeupRequestDetail, selection mrSelection, number string) *mergeRequestView {
	summary := mrSummary(detail.codeupRequestInfo, detail.Status, displayTime(detail.Updated), selection)
	view := &mergeRequestView{
		mergeRequestSummary: summary,
		WebURL:              mrWebURL(detail.WebURL), Open: summary.State == "opened", Description: renderMRContent(detail.Description),
		ReviewURL: selection.url("/"+number+"/review", ""), MergeURL: selection.url("/"+number+"/merge", ""),
		Fields: []field{
			{"代码仓库", firstNonEmpty(detail.RepositoryName, selection.repo)},
			{"创建时间", displayTime(detail.Created)},
			{"更新时间", summary.Updated},
			{"未解决评论", strconv.Itoa(detail.UnresolvedComment)},
			{"合并后的提交", detail.MergedRevision},
		},
	}
	for _, reviewer := range detail.Reviewers {
		opinion, state := "待评审", "pending"
		switch reviewer.Opinion {
		case "PASS":
			opinion, state = "已通过", "passed"
		case "NOT_PASS":
			opinion, state = "不通过", "rejected"
		default:
			if reviewer.HasReviewed {
				opinion, state = "已评审", "reviewed"
			}
		}
		view.Reviewers = append(view.Reviewers, mrReviewerView{Name: firstNonEmpty(reviewer.displayName(), "未知评审人"), Opinion: opinion, State: state})
	}
	view.MergeHint = mrMergeBlock(detail)
	switch {
	case detail.FastForward == nil:
		view.FastForwardStatus = "云效未返回快进合并状态。"
	case *detail.FastForward:
		view.CanFastForward = true
		view.FastForwardStatus = "当前支持快进合并。"
	default:
		view.FastForwardStatus = "当前不支持快进合并。"
	}
	if view.Open {
		view.MergeMethods = mrMergeMethods
	}
	return view
}

func mrWebURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}
