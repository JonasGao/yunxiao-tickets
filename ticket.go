package main

import (
	"bytes"
	"encoding/json"
	"html/template"
	"strconv"
	"strings"
	"time"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

type namedValue struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type customField struct {
	Name   string `json:"fieldName"`
	Values []struct {
		DisplayValue string `json:"displayValue"`
		Identifier   string `json:"identifier"`
	} `json:"values"`
}

type workItemDetail struct {
	ID           string          `json:"id"`
	SerialNumber string          `json:"serialNumber"`
	Subject      string          `json:"subject"`
	Category     string          `json:"categoryId"`
	Format       string          `json:"formatType"`
	Description  string          `json:"description"`
	AssignedTo   namedValue      `json:"assignedTo"`
	Creator      namedValue      `json:"creator"`
	Space        namedValue      `json:"space"`
	Sprint       namedValue      `json:"sprint"`
	WorkItemType namedValue      `json:"workitemType"`
	Labels       []namedValue    `json:"labels"`
	Versions     []namedValue    `json:"versions"`
	Created      json.RawMessage `json:"gmtCreate"`
	Modified     json.RawMessage `json:"gmtModified"`
	CustomFields []customField   `json:"customFieldValues"`
	Status       struct {
		namedValue
		DisplayName string `json:"displayName"`
	} `json:"status"`
}

type field struct {
	Name  string
	Value string
}

type relatedTicket struct {
	ID       string
	Number   string
	Title    string
	Status   string
	Assignee string
}

type relationView struct {
	Items []relatedTicket
	Error string
}

type ticketView struct {
	ID          string
	Associated  relationView
	Children    relationView
	Number      string
	Title       string
	Type        string
	Status      string
	Description template.HTML
	Fields      []field
	Labels      []string
	Raw         string
}

var (
	markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))
	richText = func() *bluemonday.Policy {
		p := bluemonday.NewPolicy()
		p.AllowElements("p", "div", "span", "br", "hr", "h1", "h2", "h3", "h4", "h5", "h6",
			"strong", "b", "em", "i", "u", "s", "del", "blockquote", "ol", "ul", "li", "pre", "code",
			"table", "thead", "tbody", "tr", "th", "td")
		p.AllowAttrs("href", "title").OnElements("a")
		p.RequireParseableURLs(true)
		p.AllowURLSchemes("https", "http")
		p.RequireNoFollowOnLinks(true)
		p.RequireNoReferrerOnLinks(true)
		return p
	}()
)

func renderDescription(description, format string) (template.HTML, error) {
	if strings.EqualFold(format, "MARKDOWN") {
		var html bytes.Buffer
		if err := markdown.Convert([]byte(description), &html); err != nil {
			return "", err
		}
		description = html.String()
	}
	// Only allow formatting and explicit links from work item content.
	return template.HTML(strings.TrimSpace(richText.Sanitize(description))), nil
}

func makeTicketView(raw json.RawMessage) (*ticketView, error) {
	var detail workItemDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		return nil, err
	}
	description, err := renderDescription(detail.Description, detail.Format)
	if err != nil {
		return nil, err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		return nil, err
	}
	categories := map[string]string{"Req": "需求", "Task": "任务", "Bug": "缺陷"}
	view := &ticketView{
		ID:          detail.ID,
		Number:      detail.SerialNumber,
		Title:       firstNonEmpty(detail.Subject, detail.SerialNumber),
		Type:        firstNonEmpty(detail.WorkItemType.Name, categories[detail.Category], detail.Category),
		Status:      firstNonEmpty(detail.Status.DisplayName, detail.Status.Name, detail.Status.ID),
		Description: description,
		Raw:         pretty.String(),
		Fields: []field{
			{"所属项目", firstNonEmpty(detail.Space.Name, detail.Space.ID)},
			{"负责人", firstNonEmpty(detail.AssignedTo.Name, detail.AssignedTo.ID)},
			{"创建人", firstNonEmpty(detail.Creator.Name, detail.Creator.ID)},
			{"所属迭代", firstNonEmpty(detail.Sprint.Name, detail.Sprint.ID)},
			{"创建时间", displayTime(detail.Created)},
			{"更新时间", displayTime(detail.Modified)},
		},
	}
	if versions := displayNames(detail.Versions); len(versions) > 0 {
		view.Fields = append(view.Fields, field{"版本", strings.Join(versions, "、")})
	}
	view.Labels = displayNames(detail.Labels)
	for _, custom := range detail.CustomFields {
		var values []string
		for _, option := range custom.Values {
			if v := firstNonEmpty(option.DisplayValue, option.Identifier); v != "" {
				values = append(values, v)
			}
		}
		if custom.Name != "" && len(values) > 0 {
			view.Fields = append(view.Fields, field{custom.Name, strings.Join(values, "、")})
		}
	}
	return view, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func displayNames(values []namedValue) []string {
	var names []string
	for _, value := range values {
		if name := firstNonEmpty(value.Name, value.ID); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func displayTime(value json.RawMessage) string {
	if len(value) == 0 || string(value) == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(value, &text); err != nil {
		text = string(value)
	}
	if parsed, err := time.Parse(time.RFC3339, text); err == nil {
		return parsed.Format("2006-01-02 15:04:05 MST")
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		if n >= 1_000_000_000_000 {
			return time.UnixMilli(n).UTC().Format("2006-01-02 15:04:05 MST")
		}
		return time.Unix(n, 0).UTC().Format("2006-01-02 15:04:05 MST")
	}
	return text
}
