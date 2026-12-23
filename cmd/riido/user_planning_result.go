package main

import (
	"maps"
	"slices"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// updated_fields describes the accepted patch, including explicit clears.
// The revision, destination identifier and command controls are not edits.
func addPlanningFields(out map[string]any, input any) {
	fields := map[string]bool{}
	add := func(key string, present bool) {
		if present {
			fields[key] = true
		}
	}
	attrs := func(values map[string]any) {
		for key := range values {
			fields[key] = true
		}
	}
	switch q := input.(type) {
	case userauth.BacklogChange:
		switch q.Action {
		case "SECTION_RENAME", "SECTION_MOVE":
			add("sectionName", q.Title != nil)
			add("sectionOrder", q.Position != nil)
		case "UPDATE":
			add("title", q.Title != nil)
			add("backlogSectionId", q.SectionID != "")
			add("labelIds", q.LabelIDs != nil)
			attrs(q.Attributes)
		}
	case userauth.IntakeChange:
		if q.Action == "UPDATE" {
			add("title", q.Title != nil)
			attrs(q.Attributes)
		}
	case userauth.MeetingEdit:
		if q.Action == "RENAME" {
			out["success"] = true
			add("title", q.Title != "")
			add("startTime", q.StartTime != "")
			add("endTime", q.EndTime != "")
			add("description", q.Description != nil || q.ClearDescription != nil)
			add("meetingLocation", q.Location != nil || q.ClearLocation != nil)
			add("isOnline", q.Online != nil)
			add("isAllDay", q.AllDay != nil)
			add("meetingColor", q.Color != nil || q.ClearColor != nil)
			add("colorPaletteId", q.PaletteID != nil || q.ClearColor != nil || q.Color != nil)
		}
	}
	if len(fields) > 0 {
		out["updated_fields"] = slices.Sorted(maps.Keys(fields))
	}
}

func addPlanningLink(args contextcli.Args, out map[string]any, r *userauth.PlanningReceipt) {
	if r == nil || r.ID == "" || r.ID != out["id"] || out["planningDataWarning"] != nil {
		return
	}
	switch r.Action {
	case "CREATE":
		if host, path := appBase(args), contextcli.BacklogPath(args.Workspace, r.TeamKey, r.ID); host != "" && path != "" {
			out["url"] = host + path
		}
	case "CONVERT":
		if link := componentLink(args, args.Workspace, "task", r.ID, r.KeyNumber); link != "" {
			out["url"] = link
		}
	}
}
