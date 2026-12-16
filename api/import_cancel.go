package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

func (p paperImports) cancelImport(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	p.withDraft(w, r, owner, func(ctx context.Context, q *dbgen.Queries, exam dbgen.Exam, job dbgen.ImportJob) (any, error) {
		if job.Status != "queued" && job.Status != "processing" {
			return nil, apiProblem{409, "import_not_running", "Only a queued or running conversion can be cancelled."}
		}
		stopped, err := q.CancelImportJob(ctx, job.ID)
		if err != nil {
			return nil, err
		}
		return describeImport(ctx, q, exam, stopped)
	})
}

func (p paperImports) watchImportClaim(ctx context.Context, cancel context.CancelFunc, job dbgen.ImportJob) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			probe, stop := context.WithTimeout(ctx, 2*time.Second)
			held, err := dbgen.New(p.db).HasActiveImportClaim(probe, dbgen.HasActiveImportClaimParams{ID: job.ID, ClaimToken: job.ClaimToken})
			stop()
			if err == nil && !held {
				cancel()
				return
			}
		}
	}
}
