package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
)

func (p paperImports) reviewIssues(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	type issueView struct {
		ID       string          `json:"id"`
		Page     int32           `json:"page"`
		Severity string          `json:"severity"`
		Reason   string          `json:"reason"`
		Evidence json.RawMessage `json:"evidence,omitempty"`
		Resolved bool            `json:"resolved"`
	}
	p.withDraft(w, r, owner, func(ctx context.Context, q *dbgen.Queries, _ dbgen.Exam, job dbgen.ImportJob) (any, error) {
		rows, err := q.ListImportReviewIssues(ctx, job.ID)
		if err != nil {
			return nil, err
		}
		out := make([]issueView, 0, len(rows))
		for _, row := range rows {
			out = append(out, issueView{ID: row.ID.String(), Page: row.PageNumber, Severity: row.Severity, Reason: row.Reason, Evidence: row.Evidence, Resolved: row.ResolvedAt.Valid})
		}
		return out, nil
	})
}

func (p paperImports) resolveImportRegion(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	issueID, err := examUUID(r.PathValue("issueId"))
	if err != nil {
		reportExamError(w, err)
		return
	}
	var input struct {
		QuestionID     string               `json:"questionId"`
		Prompt         string               `json:"prompt"`
		Choices        []string             `json:"choices"`
		Blocks         []importContentBlock `json:"blocks"`
		RegionComplete bool                 `json:"regionComplete"`
	}
	if err = readExamJSON(w, r, 128<<10, &input); err != nil {
		reportExamError(w, err)
		return
	}
	input.Prompt = strings.TrimSpace(input.Prompt)
	if (input.Prompt == "" && len(input.Blocks) == 0) || len(input.Choices) == 1 || len(input.Choices) > 12 {
		reportExamError(w, apiProblem{400, "invalid_region_repair", "Enter a verified prompt and either no choices or two to twelve choices."})
		return
	}
	for i := range input.Choices {
		input.Choices[i] = strings.TrimSpace(input.Choices[i])
		if input.Choices[i] == "" {
			reportExamError(w, apiProblem{400, "invalid_region_repair", "Each answer choice needs text."})
			return
		}
	}
	p.withDraft(w, r, owner, func(ctx context.Context, q *dbgen.Queries, exam dbgen.Exam, job dbgen.ImportJob) (any, error) {
		if job.Status != "succeeded" {
			return nil, apiProblem{409, "draft_unavailable", "Wait for conversion to finish."}
		}
		page, err := q.GetUnresolvedImportRegion(ctx, dbgen.GetUnresolvedImportRegionParams{ID: issueID, JobID: job.ID})
		if err != nil {
			return nil, err
		}
		kind := "short_answer"
		if len(input.Choices) > 0 {
			kind = "multiple_choice"
		}
		var id pgtype.UUID
		writeChoices := true
		if input.QuestionID != "" {
			id, err = examUUID(input.QuestionID)
			if err != nil {
				return nil, err
			}
			stored, err := q.GetDraftQuestionContent(ctx, dbgen.GetDraftQuestionContentParams{ExamID: exam.ID, ID: id})
			if err != nil {
				return nil, err
			}
			var content []byte
			if len(stored) > 0 {
				content, input.Prompt, err = editContentBlocks(stored, input.Blocks)
				if err != nil {
					return nil, apiProblem{400, "invalid_region_repair", "Keep the source blocks and enter the verified text."}
				}
			}
			found, err := q.RepairImportQuestion(ctx, dbgen.RepairImportQuestionParams{ExamID: exam.ID, ID: id, Type: kind, Prompt: input.Prompt, Content: content, PageNumber: page})
			if err != nil {
				return nil, err
			}
			if found != 1 {
				return nil, apiProblem{400, "invalid_region_repair", "Choose a draft question sourced from the flagged page."}
			}
			existing, err := q.ListDraftRepairChoiceText(ctx, id)
			if err != nil {
				return nil, err
			}
			writeChoices = !slices.Equal(existing, input.Choices)
			if writeChoices {
				if err = q.DeleteImportQuestionChoices(ctx, id); err != nil {
					return nil, err
				}
			}
		} else {
			if len(input.Blocks) > 0 {
				return nil, apiProblem{400, "invalid_region_repair", "Enter a verified prompt for a new question."}
			}
			position, err := q.FindImportRegionPosition(ctx, dbgen.FindImportRegionPositionParams{ExamID: exam.ID, PageNumber: page})
			if err != nil {
				return nil, err
			}
			if err = q.StageImportPositionShift(ctx, dbgen.StageImportPositionShiftParams{ExamID: exam.ID, Position: position}); err != nil {
				return nil, err
			}
			if err = q.CompleteImportPositionShift(ctx, exam.ID); err != nil {
				return nil, err
			}
			id, err = q.AddHybridQuestion(ctx, dbgen.AddHybridQuestionParams{ExamID: exam.ID, Position: position, Type: kind, Prompt: input.Prompt})
			if err != nil {
				return nil, err
			}
			if err = q.CreateImportedSource(ctx, dbgen.CreateImportedSourceParams{ExamID: exam.ID, QuestionID: id, DocumentID: job.QuestionDocumentID, PageNumber: page}); err != nil {
				return nil, err
			}
		}
		if writeChoices {
			for i, choice := range input.Choices {
				if err := q.CreateImportedChoice(ctx, dbgen.CreateImportedChoiceParams{QuestionID: id, Position: int32(i + 1), Label: string(rune('A' + i)), Content: choice}); err != nil {
					return nil, err
				}
			}
		}
		if input.RegionComplete {
			if err = q.ResolveImportRegion(ctx, issueID); err != nil {
				return nil, err
			}
		}
		return map[string]string{"id": id.String()}, nil
	})
}

func (p paperImports) draftCrop(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	source, scope, err := cropIDs(r)
	if err != nil {
		reportExamError(w, err)
		return
	}
	row, err := dbgen.New(p.db).GetDraftQuestionCrop(r.Context(), dbgen.GetDraftQuestionCropParams{ID: source, ID_2: scope, OwnerID: owner})
	if err != nil {
		reportExamError(w, err)
		return
	}
	p.serveCrop(w, r, row.ObjectKey, row.PageNumber, row.BoundingBox)
}

func (p paperImports) attemptCrop(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	source, scope, err := cropIDs(r)
	if err != nil {
		reportExamError(w, err)
		return
	}
	row, err := dbgen.New(p.db).GetAttemptQuestionCrop(r.Context(), dbgen.GetAttemptQuestionCropParams{ID: source, ID_2: scope, UserID: owner})
	if err != nil {
		reportExamError(w, err)
		return
	}
	p.serveCrop(w, r, row.ObjectKey, row.PageNumber, row.BoundingBox)
}

func cropIDs(r *http.Request) (pgtype.UUID, pgtype.UUID, error) {
	source, err := examUUID(r.PathValue("sourceId"))
	if err != nil {
		return source, pgtype.UUID{}, err
	}
	scope, err := examUUID(r.PathValue("id"))
	return source, scope, err
}

func (p paperImports) serveCrop(w http.ResponseWriter, r *http.Request, key string, page int32, raw []byte) {
	var shape sourceGeometry
	if !filepath.IsLocal(key) || filepath.Base(key) != key || json.Unmarshal(raw, &shape) != nil {
		http.Error(w, "The source region is unavailable.", http.StatusNotFound)
		return
	}
	var png bytes.Buffer
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if err := extraction.RenderCrop(ctx, &png, filepath.Join(p.dir, key), int(page), shape.Width, shape.Height, shape.Box); err != nil {
		http.Error(w, "The source region could not be rendered.", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(png.Bytes())
}

func editContentBlocks(raw []byte, blocks []importContentBlock) ([]byte, string, error) {
	var stored importQuestionContent
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, "", err
	}
	if len(stored.Blocks) != len(blocks) {
		return nil, "", fmt.Errorf("the structure of imported source blocks changed")
	}
	var prose []string
	for i, block := range blocks {
		if block.Type != stored.Blocks[i].Type || block.SourceID != stored.Blocks[i].SourceID {
			return nil, "", fmt.Errorf("the structure of imported source blocks changed")
		}
		if block.Type == "text" {
			stored.Blocks[i].Text = strings.TrimSpace(block.Text)
			if stored.Blocks[i].Text == "" {
				return nil, "", fmt.Errorf("each text block needs content")
			}
			prose = append(prose, stored.Blocks[i].Text)
		}
	}
	out, err := json.Marshal(stored)
	prompt := strings.Join(prose, "\n")
	if prompt == "" {
		prompt = "See the original question region."
	}
	return out, prompt, err
}
