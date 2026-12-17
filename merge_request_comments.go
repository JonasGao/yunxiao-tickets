package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

type codeupComment struct {
	ID       string            `json:"comment_biz_id"`
	ParentID string            `json:"parent_comment_biz_id"`
	RootID   string            `json:"root_comment_biz_id"`
	Content  string            `json:"content"`
	State    string            `json:"state"`
	Resolved *bool             `json:"resolved"`
	Deleted  bool              `json:"is_deleted"`
	Author   codeupUser        `json:"author"`
	Created  json.RawMessage   `json:"comment_time"`
	File     string            `json:"filePath"`
	Line     int               `json:"line_number"`
	Children []json.RawMessage `json:"child_comments_list"`
	Location struct {
		File string `json:"located_file_path"`
		Line int    `json:"located_line_number"`
	} `json:"location"`
}

func (c *yunxiaoClient) codeupComments(ctx context.Context, token string, selection mrSelection, number string, ids []string) ([]codeupComment, error) {
	var comments []codeupComment
	body := struct {
		State string   `json:"state"`
		IDs   []string `json:"comment_biz_id_list,omitempty"`
	}{State: "OPENED", IDs: ids}
	_, err := c.request(ctx, http.MethodPost, codeupMRPath(selection, number)+"/comments/list", token, body, &comments)
	return comments, err
}

type commentEntry struct {
	view     *mrCommentView
	parentID string
	parent   *commentEntry
}

func makeMRComments(comments []codeupComment) ([]*mrCommentView, []string) {
	byID := make(map[string]*commentEntry)
	references := make(map[string]string)
	drafts := make(map[string]bool)
	var entries []*commentEntry
	var visit func(codeupComment, string)
	visit = func(comment codeupComment, parentID string) {
		if comment.State == "DRAFT" {
			drafts[comment.ID] = true
			return
		}
		if comment.ID != comment.RootID {
			parentID = firstNonEmpty(comment.ParentID, parentID, comment.RootID)
		} else {
			parentID = firstNonEmpty(comment.ParentID, parentID)
		}
		entry, exists := byID[comment.ID]
		if !exists {
			source, line := comment.Location.File, comment.Location.Line
			if source == "" {
				source, line = comment.File, comment.Line
			}
			if source != "" && line > 0 {
				source += ":" + strconv.Itoa(line)
			}
			content := comment.Content
			if comment.Deleted {
				content = "此评论已删除。"
			}
			entry = &commentEntry{parentID: parentID, view: &mrCommentView{
				Author: firstNonEmpty(comment.Author.displayName(), "未知用户"), Created: displayTime(comment.Created),
				Context: source, Content: renderMRContent(content),
			}}
			if comment.ID != "" {
				byID[comment.ID] = entry
			}
			entries = append(entries, entry)
		} else if entry.parentID == "" {
			entry.parentID = parentID
		}
		if comment.Resolved != nil {
			entry.view.Resolution = "unresolved"
			if *comment.Resolved {
				entry.view.Resolution = "resolved"
			}
		}
		for _, raw := range comment.Children {
			var value string
			if json.Unmarshal(raw, &value) == nil {
				if !strings.HasPrefix(strings.TrimSpace(value), "{") {
					if value != "" {
						references[value] = comment.ID
					}
					continue
				}
				raw = json.RawMessage(value)
			}
			var reply codeupComment
			if json.Unmarshal(raw, &reply) == nil {
				visit(reply, comment.ID)
			}
		}
	}
	for _, comment := range comments {
		visit(comment, "")
	}
	var missingReplies []string
	for id, parentID := range references {
		if entry, ok := byID[id]; !ok {
			if !drafts[id] {
				missingReplies = append(missingReplies, id)
			}
		} else if entry.parentID == "" {
			entry.parentID = parentID
		}
	}
	var roots []*mrCommentView
	for _, entry := range entries {
		parent := byID[entry.parentID]
		for ancestor := parent; ancestor != nil; ancestor = ancestor.parent {
			if ancestor == entry {
				parent = nil
				break
			}
		}
		entry.parent = parent
		if parent == nil {
			roots = append(roots, entry.view)
		} else {
			parent.view.Replies = append(parent.view.Replies, entry.view)
		}
	}
	slices.Sort(missingReplies)
	inheritCommentResolution(roots, "unknown")
	return roots, missingReplies
}

func inheritCommentResolution(comments []*mrCommentView, inherited string) {
	for _, comment := range comments {
		comment.Resolution = firstNonEmpty(comment.Resolution, inherited)
		inheritCommentResolution(comment.Replies, comment.Resolution)
	}
}
