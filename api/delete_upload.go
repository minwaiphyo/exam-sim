package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

func (p paperImports) deleteExam(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	id, err := examUUID(r.PathValue("id"))
	if err != nil {
		reportExamError(w, err)
		return
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := q.LockExamStudent(ctx, owner); err != nil {
			return err
		}
		if _, err := q.LockOwnedExamForDelete(ctx, dbgen.LockOwnedExamForDeleteParams{ID: id, OwnerID: owner}); err != nil {
			return err
		}
		documents, err := q.LockExamDocumentsForDelete(ctx, id)
		if err != nil {
			return err
		}

		// Lock existing attempts before clearing their answers. Starting an attempt
		// also locks the exam, so no new attempt can appear during deletion.
		for _, step := range []func(context.Context, pgtype.UUID) error{
			q.LockExamAttemptsForDelete,
			q.DeleteExamAttemptAnswers,
			q.DeleteExamAttempts,
			q.DeleteExamPreferences,
			q.DeleteExamQuestionSources,
			q.DeleteExamChoices,
			q.DeleteExamQuestions,
			q.DeleteExamImportJobs,
			q.DeleteUploadedExam,
		} {
			if err := step(ctx, id); err != nil {
				return err
			}
		}
		return q.QueueUnlinkedPDFDeletions(ctx, dbgen.QueueUnlinkedPDFDeletionsParams{DocumentIds: documents, OwnerID: owner})
	})
	if err != nil {
		reportExamError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p paperImports) cleanupDeletedPDFs(ctx context.Context, q *dbgen.Queries) error {
	keys, err := q.ListPendingPDFDeletions(ctx)
	if err != nil {
		return err
	}
	var failures error
	for _, key := range keys {
		if !filepath.IsLocal(key) || filepath.Base(key) != key || filepath.Ext(key) != ".pdf" {
			failures = errors.Join(failures, errors.New("invalid queued PDF storage key"))
			continue
		}
		if err := os.Remove(filepath.Join(p.dir, key)); err != nil && !errors.Is(err, os.ErrNotExist) {
			failures = errors.Join(failures, err)
			continue
		}
		failures = errors.Join(failures, q.FinishPDFDeletion(ctx, key))
	}
	return failures
}
