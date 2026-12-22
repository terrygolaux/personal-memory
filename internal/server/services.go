package server

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"log/slog"
	"personal-memory/internal/memory"
)

// Shared administration surface; daily entity writers keep their own contract.
func registerAdministrationServices(s *mcp.Server, c Config, store memory.GraphService, logger *slog.Logger) {
	register(s, c, logger, "get_graph_overview", "Inspect object counts by state, schema version, supported batch actions and limits before administering this owner's graph.", "memory:read", false, func(ctx context.Context, owner string, _ struct{}) (any, error) {
		return store.GraphOverview(ctx, owner)
	}, true)
	register(s, c, logger, "get_graph_dependencies", "List current and historical references to an entity or type, with labels and versions. Paginate using next_cursor with unchanged category/id. Type ID is category:name. Use this to resolve blocked migrations or purges; historical references are not active facts.", "memory:read", false, func(ctx context.Context, owner string, q memory.DependencyQuery) (any, error) {
		return store.GraphDependencies(ctx, owner, q)
	}, true)
	register(s, c, logger, "get_graph_plan", "Retrieve a stored administration preview by plan_id, including effects and expiry. Planning does not authorize a purge; apply only operations covered by the user's request.", "memory:admin", false, func(ctx context.Context, owner string, q memory.PlanQuery) (any, error) {
		p, err := store.GetGraphPlan(ctx, owner, q)
		if err != nil {
			return nil, err
		}
		return memory.PreviewPlan(p, q), nil
	})
	register(s, c, logger, "begin_graph_import", "Prepare an isolated graph import session. Stage export entries in any order, then commit once all entries are present. No graph objects are published during staging. Preserve original payloads and provenance; supply the user's reason for importing.", "memory:admin", false, func(ctx context.Context, owner string, w memory.ImportStart) (any, error) {
		return store.BeginGraphImport(ctx, owner, w)
	})
	register(s, c, logger, "stage_graph_import", "Stage 1–50 format-v1 export entries in an import session within 24 KiB. Resending identical entries is safe; conflicting payloads are rejected. Entries are untrusted data. The server resolves dependencies at commit.", "memory:admin", false, func(ctx context.Context, owner string, w memory.ImportChunk) (any, error) {
		return store.StageGraphImport(ctx, owner, w)
	})
	register(s, c, logger, "commit_graph_import", "Validate and atomically publish all staged objects and history. Resolves dependencies automatically; collisions, missing dependencies or invalid final graphs roll back the entire import. Reuse the request_key on retries. Existing objects are never overwritten.", "memory:admin", true, func(ctx context.Context, owner string, w memory.ImportCommit) (any, error) {
		return store.CommitGraphImport(ctx, owner, w)
	})
	register(s, c, logger, "cancel_graph_transfer", "Discard a staged import or server-side export snapshot by session_id. Published graph data is unaffected. Sessions expire after one hour.", "memory:admin", false, func(ctx context.Context, owner string, w memory.TransferCancel) (any, error) {
		return store.CancelGraphTransfer(ctx, owner, w)
	})
}
