package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/nostreka/tasks/internal/shortid"
	"github.com/nostreka/tasks/internal/textsafe"
	"github.com/spf13/cobra"
)

// metaprojectRef is the CLI-side decode of the daemon's metaproject shape.
// Metadata stays as raw JSON per key so opaque doc/repo references survive the
// round trip without the CLI imposing a value type.
type metaprojectRef struct {
	ID        int64                      `json:"id"`
	UID       string                     `json:"uid"`
	Name      string                     `json:"name"`
	Body      string                     `json:"body"`
	Metadata  map[string]json.RawMessage `json:"metadata"`
	Author    string                     `json:"author"`
	Revision  int64                      `json:"revision"`
	CreatedAt string                     `json:"created_at"`
	UpdatedAt string                     `json:"updated_at"`
}

type metaprojectEnvelope struct {
	Metaproject metaprojectRef `json:"metaproject"`
	Changed     bool           `json:"changed"`
}

// metaprojectIssueRow is the subset of the global issues list shape the
// metaproject member listing renders.
type metaprojectIssueRow struct {
	UID         string `json:"uid"`
	ShortID     string `json:"short_id"`
	QualifiedID string `json:"qualified_id"`
	Title       string `json:"title"`
	Status      string `json:"status"`
}

// metaprojectShowJSON is the CLI-composed --json envelope for
// `ntsk metaprojects show`: the group plus its members in one payload, so a
// JSON consumer does not have to issue the follow-up request the human
// rendering already makes.
type metaprojectShowJSON struct {
	Metaproject metaprojectRef        `json:"metaproject"`
	Issues      []metaprojectIssueRow `json:"issues"`
}

func newMetaprojectsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "metaprojects",
		Short: "group issues from any project into a cross-project metaproject",
	}
	cmd.AddCommand(
		metaprojectsListCmd(),
		metaprojectsCreateCmd(),
		metaprojectsShowCmd(),
		metaprojectsEditCmd(),
		metaprojectsRemoveCmd(),
		metaprojectsAddCmd(),
		metaprojectsRmCmd(),
	)
	return cmd
}

// dialMetaprojectDaemon resolves the daemon and fails closed when it predates
// the metaproject endpoints. Without the handshake an older daemon answers
// every metaproject route with a bare 404, which reads as "no such group"
// rather than "this daemon cannot do groups at all".
func dialMetaprojectDaemon(cmd *cobra.Command) (daemonAPI, error) {
	a, err := dialDaemon(cmd.Context())
	if err != nil {
		return daemonAPI{}, err
	}
	if err := requireDaemonAPIVersion(a.ctx, a.client, a.baseURL,
		apiVersionMetaprojects, "ntsk metaprojects"); err != nil {
		return daemonAPI{}, err
	}
	return a, nil
}

// metaprojectPath builds a metaproject route. The ref is a group UID or name
// and travels as one path segment.
func metaprojectPath(ref, suffix string) string {
	return "/api/v1/metaprojects/" + url.PathEscape(ref) + suffix
}

func validateMetaprojectRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", &cliError{
			Message:  "metaproject ref must be non-empty (a group uid or name)",
			Kind:     kindValidation,
			ExitCode: ExitValidation,
		}
	}
	return ref, nil
}

func metaprojectsListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "list metaprojects",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := dialMetaprojectDaemon(cmd)
			if err != nil {
				return err
			}
			bs, emitted, err := a.passthrough(cmd, http.MethodGet, "/api/v1/metaprojects", nil)
			if err != nil || emitted {
				return err
			}
			var b struct {
				Metaprojects []metaprojectRef `json:"metaprojects"`
			}
			if err := json.Unmarshal(bs, &b); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if currentOutputMode() == outputAgent {
				if _, err := fmt.Fprintf(out, "OK metaprojects count=%d\n", len(b.Metaprojects)); err != nil {
					return err
				}
				for _, mp := range b.Metaprojects {
					if err := writeAgentKVRow(out,
						agentRowField("metaproject", mp.Name),
						agentRowField("uid", mp.UID),
						agentRowField("revision", fmt.Sprintf("rev-%d", mp.Revision)),
					); err != nil {
						return err
					}
				}
				return nil
			}
			for _, mp := range b.Metaprojects {
				if _, err := fmt.Fprintf(out, "%s  %s\n",
					mp.UID, textsafe.Line(mp.Name)); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func parseMetaprojectMetadata(flags []string, asJSON bool) (map[string]json.RawMessage, error) {
	values, err := parseCreateMeta(flags)
	if err != nil || !asJSON {
		return values, err
	}
	for key, encoded := range values {
		var raw string
		if err := json.Unmarshal(encoded, &raw); err != nil {
			return nil, err
		}
		value, err := parseMetaValue(raw, true, "null removes a key; use edit --unset-meta instead")
		if err != nil {
			return nil, err
		}
		values[key] = value
	}
	return values, nil
}

func metaprojectsCreateCmd() *cobra.Command {
	var src BodySources
	var meta []string
	var jsonValue bool
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "create a metaproject",
		Args:  cobra.ExactArgs(1),
	}
	cmd.Flags().StringVar(&src.Body, "body", "", "metaproject purpose")
	cmd.Flags().StringVar(&src.File, "body-file", "", "read purpose from file")
	cmd.Flags().BoolVar(&src.Stdin, "body-stdin", false, "read purpose from stdin")
	cmd.Flags().StringArrayVar(&meta, "meta", nil,
		"initial metadata key=value (repeatable; value stored as a JSON string)")
	cmd.Flags().BoolVar(&jsonValue, "json-value", false, "parse --meta values as JSON")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		src.BodySet = cmd.Flags().Changed("body")
		src.FileSet = cmd.Flags().Changed("body-file")

		name := strings.TrimSpace(args[0])
		if name == "" {
			return &cliError{
				Message:  "metaproject name must be non-empty",
				Kind:     kindValidation,
				ExitCode: ExitValidation,
			}
		}
		metaMap, err := parseMetaprojectMetadata(meta, jsonValue)
		if err != nil {
			return err
		}
		body, err := resolveBody(src, cmd.InOrStdin())
		if err != nil {
			return bodySourceError(err)
		}
		a, err := dialMetaprojectDaemon(cmd)
		if err != nil {
			return err
		}
		actor, _ := resolveActor(a.ctx, flags.As, nil)
		req := map[string]any{"name": name, "actor": actor}
		if body != "" {
			req["body"] = body
		}
		if len(metaMap) > 0 {
			req["metadata"] = metaMap
		}
		bs, emitted, err := a.passthrough(cmd, http.MethodPost, "/api/v1/metaprojects", req)
		if err != nil || emitted {
			return err
		}
		var b metaprojectEnvelope
		if err := json.Unmarshal(bs, &b); err != nil {
			return err
		}
		if currentOutputMode() == outputAgent {
			return writeAgentMetaprojectAction(cmd.OutOrStdout(), "create",
				agentRowField("metaproject", b.Metaproject.Name),
				agentRowField("uid", b.Metaproject.UID),
				agentRowField("changed", strconv.FormatBool(b.Changed)),
			)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "created metaproject %s (%s)\n",
			textsafe.Line(b.Metaproject.Name), b.Metaproject.UID)
		return err
	}
	return cmd
}

func metaprojectsShowCmd() *cobra.Command {
	var status string
	var limit int
	cmd := &cobra.Command{
		Use:   "show <metaproject>",
		Short: "show a metaproject and its member issues",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := validateMetaprojectRef(args[0])
			if err != nil {
				return err
			}
			if limit < 0 {
				return &cliError{
					Message:  "--limit must be non-negative",
					Kind:     kindValidation,
					ExitCode: ExitValidation,
				}
			}
			a, err := dialMetaprojectDaemon(cmd)
			if err != nil {
				return err
			}
			var group struct {
				Metaproject metaprojectRef `json:"metaproject"`
			}
			if err := a.decode(http.MethodGet, metaprojectPath(ref, ""), nil, &group); err != nil {
				return err
			}
			params := url.Values{}
			if status != "" && status != "all" {
				params.Set("status", status)
			}
			if limit > 0 {
				params.Set("limit", strconv.Itoa(limit))
			}
			issuesPath := metaprojectPath(ref, "/issues")
			if encoded := params.Encode(); encoded != "" {
				issuesPath += "?" + encoded
			}
			var members struct {
				Issues []metaprojectIssueRow `json:"issues"`
			}
			if err := a.decode(http.MethodGet, issuesPath, nil, &members); err != nil {
				return err
			}
			return printMetaprojectShow(cmd, group.Metaproject, members.Issues)
		},
	}
	cmd.Flags().StringVar(&status, "status", "open", "filter members by status: open|closed|all")
	cmd.Flags().IntVar(&limit, "limit", 0, "max member rows (0 = no limit)")
	return cmd
}

func printMetaprojectShow(cmd *cobra.Command, mp metaprojectRef, issues []metaprojectIssueRow) error {
	out := cmd.OutOrStdout()
	switch currentOutputMode() {
	case outputJSON:
		if issues == nil {
			issues = []metaprojectIssueRow{}
		}
		var buf bytes.Buffer
		if err := emitJSON(&buf, metaprojectShowJSON{Metaproject: mp, Issues: issues}); err != nil {
			return err
		}
		_, err := fmt.Fprint(out, buf.String())
		return err
	case outputAgent:
		if _, err := fmt.Fprintf(out, "OK metaprojects count=1 issues=%d\n", len(issues)); err != nil {
			return err
		}
		if err := writeAgentKVRow(out,
			agentRowField("metaproject", mp.Name),
			agentRowField("uid", mp.UID),
			agentRowField("revision", fmt.Sprintf("rev-%d", mp.Revision)),
			agentRowField("author", mp.Author),
		); err != nil {
			return err
		}
		for _, issue := range issues {
			if err := writeAgentKVRow(out,
				agentRowField("issue", issue.QualifiedID),
				agentRowField("status", issue.Status),
				agentRowField("title", issue.Title),
			); err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := fmt.Fprintf(out, "%s  %s  rev-%d\n",
		mp.UID, textsafe.Line(mp.Name), mp.Revision); err != nil {
		return err
	}
	if body := strings.TrimSpace(mp.Body); body != "" {
		if _, err := fmt.Fprintf(out, "\n%s\n", textsafe.Block(body)); err != nil {
			return err
		}
	}
	if len(mp.Metadata) > 0 {
		if _, err := fmt.Fprintln(out, "\nmetadata:"); err != nil {
			return err
		}
		for _, key := range sortedMetaKeys(mp.Metadata) {
			if _, err := fmt.Fprintf(out, "  %s = %s\n",
				textsafe.Line(key), textsafe.Line(string(compactRaw(mp.Metadata[key])))); err != nil {
				return err
			}
		}
	}
	if _, err := fmt.Fprintf(out, "\nissues (%d):\n", len(issues)); err != nil {
		return err
	}
	for _, issue := range issues {
		if _, err := fmt.Fprintf(out, "  %s  %s  %s\n",
			issue.QualifiedID, issue.Status, textsafe.Line(issue.Title)); err != nil {
			return err
		}
	}
	return nil
}

func metaprojectsEditCmd() *cobra.Command {
	var src BodySources
	var name string
	var meta []string
	var jsonValue bool
	var unsetMeta []string
	cmd := &cobra.Command{
		Use:   "edit <metaproject>",
		Short: "edit a metaproject's name, purpose, or metadata",
		Args:  cobra.ExactArgs(1),
	}
	cmd.Flags().StringVar(&name, "name", "", "new metaproject name")
	cmd.Flags().StringVar(&src.Body, "body", "", "new purpose")
	cmd.Flags().StringVar(&src.File, "body-file", "", "read new purpose from file")
	cmd.Flags().BoolVar(&src.Stdin, "body-stdin", false, "read new purpose from stdin")
	cmd.Flags().StringArrayVar(&meta, "meta", nil,
		"set metadata key=value (repeatable; value stored as a JSON string)")
	cmd.Flags().BoolVar(&jsonValue, "json-value", false, "parse --meta values as JSON")
	cmd.Flags().StringArrayVar(&unsetMeta, "unset-meta", nil,
		"clear metadata key (repeatable)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		src.BodySet = cmd.Flags().Changed("body")
		src.FileSet = cmd.Flags().Changed("body-file")

		ref, err := validateMetaprojectRef(args[0])
		if err != nil {
			return err
		}
		patch, err := parseMetaprojectMetadata(meta, jsonValue)
		if err != nil {
			return err
		}
		for _, key := range unsetMeta {
			key = strings.TrimSpace(key)
			if key == "" {
				return &cliError{
					Message:  "--unset-meta must name a non-empty key",
					Kind:     kindUsage,
					ExitCode: ExitUsage,
				}
			}
			if _, clash := patch[key]; clash {
				return &cliError{
					Message:  fmt.Sprintf("--meta and --unset-meta both target %q", key),
					Kind:     kindUsage,
					ExitCode: ExitUsage,
				}
			}
			if patch == nil {
				patch = map[string]json.RawMessage{}
			}
			patch[key] = json.RawMessage("null")
		}
		body, err := resolveBody(src, cmd.InOrStdin())
		if err != nil {
			return bodySourceError(err)
		}
		bodyChanged := src.BodySet || src.FileSet || src.Stdin
		if !cmd.Flags().Changed("name") && !bodyChanged && len(patch) == 0 {
			return &cliError{
				Message:  "nothing to edit: pass --name, a body source, --meta, or --unset-meta",
				Kind:     kindUsage,
				ExitCode: ExitUsage,
			}
		}
		if cmd.Flags().Changed("name") && strings.TrimSpace(name) == "" {
			return &cliError{
				Message:  "--name must be non-empty",
				Kind:     kindValidation,
				ExitCode: ExitValidation,
			}
		}
		a, err := dialMetaprojectDaemon(cmd)
		if err != nil {
			return err
		}
		revision, err := fetchMetaprojectRevision(a, ref)
		if err != nil {
			return err
		}
		actor, _ := resolveActor(a.ctx, flags.As, nil)
		req := map[string]any{"actor": actor}
		if cmd.Flags().Changed("name") {
			req["name"] = strings.TrimSpace(name)
		}
		if bodyChanged {
			req["body"] = body
		}
		if len(patch) > 0 {
			req["metadata"] = patch
		}
		bs, err := a.doWithHeaders(http.MethodPatch, metaprojectPath(ref, ""),
			map[string]string{"If-Match": fmt.Sprintf(`"rev-%d"`, revision)}, req)
		if err != nil {
			return err
		}
		if currentOutputMode() == outputJSON {
			var buf bytes.Buffer
			if err := emitJSON(&buf, json.RawMessage(bs)); err != nil {
				return err
			}
			_, err := fmt.Fprint(cmd.OutOrStdout(), buf.String())
			return err
		}
		var b metaprojectEnvelope
		if err := json.Unmarshal(bs, &b); err != nil {
			return err
		}
		if currentOutputMode() == outputAgent {
			return writeAgentMetaprojectAction(cmd.OutOrStdout(), "edit",
				agentRowField("metaproject", b.Metaproject.Name),
				agentRowField("uid", b.Metaproject.UID),
				agentRowField("revision", fmt.Sprintf("rev-%d", b.Metaproject.Revision)),
				agentRowField("changed", strconv.FormatBool(b.Changed)),
			)
		}
		if !b.Changed {
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "metaproject %s unchanged\n",
				textsafe.Line(b.Metaproject.Name))
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "updated metaproject %s (rev-%d)\n",
			textsafe.Line(b.Metaproject.Name), b.Metaproject.Revision)
		return err
	}
	return cmd
}

func metaprojectsRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <metaproject>",
		Short: "delete a metaproject (member issues are untouched)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := validateMetaprojectRef(args[0])
			if err != nil {
				return err
			}
			a, err := dialMetaprojectDaemon(cmd)
			if err != nil {
				return err
			}
			revision, err := fetchMetaprojectRevision(a, ref)
			if err != nil {
				return err
			}
			actor, _ := resolveActor(a.ctx, flags.As, nil)
			path := metaprojectPath(ref, "") + "?actor=" + url.QueryEscape(actor)
			if _, err := a.doWithHeaders(http.MethodDelete, path,
				map[string]string{"If-Match": fmt.Sprintf(`"rev-%d"`, revision)}, nil); err != nil {
				return err
			}
			if currentOutputMode() == outputJSON {
				var buf bytes.Buffer
				if err := emitJSON(&buf, map[string]any{"metaproject": ref, "removed": true}); err != nil {
					return err
				}
				_, err := fmt.Fprint(cmd.OutOrStdout(), buf.String())
				return err
			}
			if currentOutputMode() == outputAgent {
				return writeAgentMetaprojectAction(cmd.OutOrStdout(), "remove",
					agentRowField("metaproject", ref),
				)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(),
				"removed metaproject %s; member issues are unchanged\n", textsafe.Line(ref))
			return err
		},
	}
}

func metaprojectsAddCmd() *cobra.Command {
	return newMetaprojectMembershipCmd("add", http.MethodPost,
		"add <metaproject> <ref>...",
		"add issues to a metaproject")
}

func metaprojectsRmCmd() *cobra.Command {
	return newMetaprojectMembershipCmd("rm", http.MethodDelete,
		"rm <metaproject> <ref>...",
		"remove issues from a metaproject")
}

// newMetaprojectMembershipCmd builds add/rm. Both send every issue in one
// request so a multi-ref call either lands entirely or not at all; the DELETE
// carries a JSON body for that reason.
func newMetaprojectMembershipCmd(action, method, use, short string) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := validateMetaprojectRef(args[0])
			if err != nil {
				return err
			}
			a, err := dialMetaprojectDaemon(cmd)
			if err != nil {
				return err
			}
			uids, err := resolveIssueUIDs(a, args[1:])
			if err != nil {
				return err
			}
			actor, _ := resolveActor(a.ctx, flags.As, nil)
			bs, emitted, err := a.passthrough(cmd, method, metaprojectPath(ref, "/members"),
				map[string]any{"issue_uids": uids, "actor": actor})
			if err != nil || emitted {
				return err
			}
			var b struct {
				Changed bool `json:"changed"`
			}
			if err := json.Unmarshal(bs, &b); err != nil {
				return err
			}
			if currentOutputMode() == outputAgent {
				return writeAgentMetaprojectAction(cmd.OutOrStdout(), action,
					agentRowField("metaproject", ref),
					agentRowField("issues", strconv.Itoa(len(uids))),
					agentRowField("changed", strconv.FormatBool(b.Changed)),
				)
			}
			if !b.Changed {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "metaproject %s unchanged\n", textsafe.Line(ref))
				return err
			}
			verb := "added"
			preposition := "to"
			if action == "rm" {
				verb = "removed"
				preposition = "from"
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s %s %s metaproject %s\n",
				verb, pluralCount(int64(len(uids)), "issue"), preposition, textsafe.Line(ref))
			return err
		},
	}
}

func fetchMetaprojectRevision(a daemonAPI, ref string) (int64, error) {
	var out struct {
		Metaproject metaprojectRef `json:"metaproject"`
	}
	if err := a.decode(http.MethodGet, metaprojectPath(ref, ""), nil, &out); err != nil {
		return 0, err
	}
	return out.Metaproject.Revision, nil
}

// resolveIssueUIDs turns positional issue refs into the canonical UIDs the
// membership endpoint expects, preserving order and dropping duplicates.
//
// A full 26-char ULID is passed through without a lookup: `metaprojects rm`
// must be able to drop a member whose issue is temporarily missing from the
// local federation projection, and a lookup would 404 before the removal could
// be sent. Every other ref form (bare short_id, qualified "project#abc4") is
// resolved against its project the same way `ntsk show` resolves it.
func resolveIssueUIDs(a daemonAPI, refs []string) ([]string, error) {
	start, err := resolveStartPath(flags.Workspace)
	if err != nil {
		return nil, err
	}
	bareProject := strings.TrimSpace(flags.Project)
	if bareProject == "" {
		bareProject = workspaceProjectName(start)
	}
	uids := make([]string, 0, len(refs))
	seen := make(map[string]bool, len(refs))
	for _, raw := range refs {
		uid, err := resolveIssueUID(a, start, bareProject, raw)
		if err != nil {
			return nil, err
		}
		if seen[uid] {
			continue
		}
		seen[uid] = true
		uids = append(uids, uid)
	}
	if len(uids) == 0 {
		return nil, &cliError{
			Message:  "at least one issue ref is required",
			Kind:     kindValidation,
			ExitCode: ExitValidation,
		}
	}
	return uids, nil
}

func resolveIssueUID(a daemonAPI, startPath, bareProject, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if parsed, err := shortid.Parse(trimmed); err == nil && parsed.ULID != "" {
		return parsed.ULID, nil
	}
	parsed, err := ResolveRef(trimmed, bareProject)
	if err != nil {
		return "", &cliError{Message: err.Error(), Kind: kindValidation, ExitCode: ExitValidation}
	}
	pid, _, err := resolveProjectIDAndNameForRef(a, startPath, parsed.ProjectName, false)
	if err != nil {
		return "", err
	}
	var out struct {
		Issue struct {
			UID string `json:"uid"`
		} `json:"issue"`
	}
	if err := a.decode(http.MethodGet,
		fmt.Sprintf("/api/v1/projects/%d/issues/%s", pid, url.PathEscape(parsed.RefForAPI)),
		nil, &out); err != nil {
		return "", err
	}
	if out.Issue.UID == "" {
		return "", &cliError{
			Message:  fmt.Sprintf("issue %q resolved without a uid", trimmed),
			Kind:     kindNotFound,
			ExitCode: ExitNotFound,
		}
	}
	return out.Issue.UID, nil
}

// bodySourceError maps resolveBody's mutually-exclusive-sources failure to a
// usage exit and everything else to a validation exit, matching `ntsk create`.
func bodySourceError(err error) error {
	code := ExitValidation
	if strings.HasPrefix(err.Error(), "must pass exactly one of") {
		code = ExitUsage
	}
	return &cliError{Message: err.Error(), Kind: kindForExit(code), ExitCode: code}
}

func writeAgentMetaprojectAction(w io.Writer, action string, fields ...agentField) error {
	if _, err := fmt.Fprintf(w, "OK metaproject action=%s", agentValue(action)); err != nil {
		return err
	}
	for _, f := range fields {
		if f.value == nil {
			continue
		}
		if _, err := fmt.Fprintf(w, " %s=%s", f.name, agentValue(*f.value)); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w)
	return err
}
