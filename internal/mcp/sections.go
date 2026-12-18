package mcpserver

import (
	"context"
	"sync"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolSectionInput loads one section's typed tools into the MCP catalog.
type ToolSectionInput struct{}

// ToolSectionOutput reports the tools available through one section.
type ToolSectionOutput struct {
	Section   string   `json:"section"`
	Available bool     `json:"available"`
	Loaded    bool     `json:"loaded"`
	Tools     []string `json:"tools"`
}

type toolSection struct {
	loader      string
	section     string
	title       string
	description string
	tools       []string
	available   bool
	register    func(*sdkmcp.Server, toolHandlers)
}

func registerSectionLoaders(server *sdkmcp.Server, options Options) {
	handlers := toolHandlers{options: options}
	sections := toolSections(
		options.StorageAdmin != nil,
		options.EnableTokenAdmin && options.Scope.Mode() == ScopeAll,
	)
	loaded := make(map[string]bool, len(sections))
	var mutex sync.Mutex
	for _, definition := range sections {
		addTool(server, definition.loader, definition.title, definition.description,
			toolHints(true, false, false),
			func(_ context.Context, _ *sdkmcp.CallToolRequest, _ ToolSectionInput) (*sdkmcp.CallToolResult, ToolSectionOutput, error) {
				mutex.Lock()
				defer mutex.Unlock()
				if definition.available && !loaded[definition.section] {
					definition.register(server, handlers)
					loaded[definition.section] = true
				}
				return successResult(), ToolSectionOutput{
					Section: definition.section, Available: definition.available,
					Loaded: loaded[definition.section], Tools: append([]string(nil), definition.tools...),
				}, nil
			})
	}
}

func toolSections(storageAvailable, tokenAdminAvailable bool) []toolSection {
	return []toolSection{
		{
			loader: "tasks.load_activity", section: "activity", title: "Load activity tools",
			description: "Load typed digest and event-stream tools, then refresh the MCP tool list.",
			tools:       []string{"tasks.digest", "tasks.events"}, available: true, register: registerActivityTools,
		},
		{
			loader: "tasks.load_external_roots", section: "external_roots", title: "Load external-root tools",
			description: "Load typed connector discovery, field mapping, and issue bridge tools, then refresh the MCP tool list.",
			tools: []string{
				"tasks.bridge_bind", "tasks.bridge_pause", "tasks.bridge_reconcile",
				"tasks.bridge_resolve_comment", "tasks.bridge_resolve_field", "tasks.bridge_resume",
				"tasks.bridge_show", "tasks.bridge_unbind", "tasks.connector_field_map",
				"tasks.connector_field_unmap", "tasks.connector_fields", "tasks.connectors",
			},
			available: true, register: registerExternalRootTools,
		},
		{
			loader: "tasks.load_federation", section: "federation", title: "Load federation tools",
			description: "Load typed federation status, enrollment revocation, rebind, leave, and quarantine tools, then refresh the MCP tool list.",
			tools:       []string{"tasks.federation_enrollment_revoke", "tasks.federation_leave", "tasks.federation_quarantine", "tasks.federation_rebind", "tasks.federation_status"},
			available:   true, register: registerFederationTools,
		},
		{
			loader: "tasks.load_import", section: "import", title: "Load import tools",
			description: "Load the typed structured issue-import tool, then refresh the MCP tool list.",
			tools:       []string{"tasks.import_issues"}, available: true, register: registerImportTools,
		},
		{
			loader: "tasks.load_issue_discovery", section: "issue_discovery", title: "Load issue discovery tools",
			description: "Load typed issue search, list, show, ready, next, label, and graph tools, then refresh the MCP tool list.",
			tools:       []string{"tasks.graph", "tasks.labels", "tasks.list", "tasks.next", "tasks.ready", "tasks.search", "tasks.show"},
			available:   true, register: registerIssueDiscoveryTools,
		},
		{
			loader: "tasks.load_issue_lifecycle", section: "issue_lifecycle", title: "Load issue lifecycle tools",
			description: "Load typed close, reopen, delete, restore, purge, wait, and close-audit tools, then refresh the MCP tool list.",
			tools:       []string{"tasks.audit_closes", "tasks.close", "tasks.delete", "tasks.purge", "tasks.reopen", "tasks.restore", "tasks.wait"},
			available:   true, register: registerIssueLifecycleTools,
		},
		{
			loader: "tasks.load_issue_mutation", section: "issue_mutation", title: "Load issue mutation tools",
			description: "Load typed issue creation, edit, comment, claim, label, metadata, planning-date, and move tools, then refresh the MCP tool list.",
			tools:       []string{"tasks.claim", "tasks.comment", "tasks.create", "tasks.edit", "tasks.edit_comment", "tasks.move", "tasks.set_deadline", "tasks.set_label", "tasks.set_metadata", "tasks.set_schedule"},
			available:   true, register: registerIssueMutationTools,
		},
		{
			loader: "tasks.load_leases", section: "leases", title: "Load lease tools",
			description: "Load typed federation lease status and mutation tools, then refresh the MCP tool list.",
			tools:       []string{"tasks.lease", "tasks.lease_force_release", "tasks.lease_status", "tasks.lease_steal"},
			available:   true, register: registerLeaseTools,
		},
		{
			loader: "tasks.load_projects", section: "projects", title: "Load project tools",
			description: "Load typed project discovery and administration tools, then refresh the MCP tool list.",
			tools:       []string{"tasks.project_create", "tasks.project_merge", "tasks.project_purge", "tasks.project_remove", "tasks.project_restore", "tasks.project_update", "tasks.projects"},
			available:   true, register: registerProjectTools,
		},
		{
			loader: "tasks.load_recurrence", section: "recurrence", title: "Load recurrence tools",
			description: "Load typed recurrence discovery and administration tools, then refresh the MCP tool list.",
			tools:       []string{"tasks.recurrence_delete", "tasks.recurrence_update", "tasks.recurrences"},
			available:   true, register: registerRecurrenceTools,
		},
		{
			loader: "tasks.load_storage", section: "storage", title: "Load storage tools",
			description: "Load typed JSONL storage tools when host storage was enabled at startup, then refresh the MCP tool list.",
			tools:       []string{"tasks.storage_export", "tasks.storage_import"}, available: storageAvailable, register: registerStorageTools,
		},
		{
			loader: "tasks.load_sync", section: "sync", title: "Load synchronization tools",
			description: "Load typed GitHub synchronization tools, then refresh the MCP tool list.",
			tools:       []string{"tasks.sync_once", "tasks.sync_status", "tasks.sync_update"}, available: true, register: registerSyncTools,
		},
		{
			loader: "tasks.load_system", section: "system", title: "Load system tools",
			description: "Load the typed redacted daemon system-information tool, then refresh the MCP tool list.",
			tools:       []string{"tasks.system"}, available: true, register: registerSystemTools,
		},
		{
			loader: "tasks.load_tokens", section: "tokens", title: "Load token tools",
			description: "Load typed token administration tools when explicitly enabled at startup, then refresh the MCP tool list.",
			tools:       []string{"tasks.token_create", "tasks.token_revoke", "tasks.tokens"}, available: tokenAdminAvailable, register: registerTokenTools,
		},
	}
}
