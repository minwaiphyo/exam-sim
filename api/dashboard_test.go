package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func dashboardRequest(a localAuth, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	a.registerDashboardRoutes(mux)
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	http.NewCrossOriginProtection().Handler(mux).ServeHTTP(response, request)
	return response
}

func decodeDashboardResponse[T any](t *testing.T, response *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if response.Code != status {
		t.Fatalf("got %d, want %d: %s", response.Code, status, response.Body)
	}
	var result T
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func createDashboardAccount(t *testing.T, a localAuth, email string) (pgtype.UUID, *http.Cookie) {
	t.Helper()
	cookie := loginAuthTestAccount(t, a, createAuthTestAccount(t, a, email), nil)
	var id pgtype.UUID
	if err := a.db.QueryRow(context.Background(), "SELECT id FROM local_accounts WHERE email = $1", email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id, cookie
}

func TestDashboardExamVisibilityAndPreferences(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	ownerID, owner := createDashboardAccount(t, a, "owner@example.test")
	_, other := createDashboardAccount(t, a, "other@example.test")
	ctx := context.Background()
	var privateID pgtype.UUID
	if err := a.db.QueryRow(ctx, "INSERT INTO exams (owner_id, title) VALUES ($1, 'Private paper') RETURNING id", ownerID).Scan(&privateID); err != nil {
		t.Fatal(err)
	}

	if _, err := a.db.Exec(ctx, "INSERT INTO questions (exam_id, position, type, prompt) VALUES ($1, 1, 'short_answer', 'Explain your answer')", privateID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, "UPDATE exams SET publication_state = 'published', published_at = now() WHERE id = $1", privateID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, "INSERT INTO exams (owner_id, title) VALUES ($1, 'Unpublished draft')", ownerID); err != nil {
		t.Fatal(err)
	}

	unauthorized := decodeDashboardResponse[dashboardErrorResponse](t, dashboardRequest(a, http.MethodGet, "/api/exams", "", nil), http.StatusUnauthorized)
	if unauthorized.Error.Code != "unauthorized" {
		t.Fatal("expected a dashboard authentication error")
	}

	ownerList := decodeDashboardResponse[dashboardExamList](t, dashboardRequest(a, http.MethodGet, "/api/exams", "", owner), http.StatusOK)
	otherList := decodeDashboardResponse[dashboardExamList](t, dashboardRequest(a, http.MethodGet, "/api/exams", "", other), http.StatusOK)
	if len(ownerList.Exams) != 2 || len(otherList.Exams) != 1 {
		t.Fatalf("unexpected visibility: owner=%+v other=%+v", ownerList.Exams, otherList.Exams)
	}
	demo := otherList.Exams[0]
	if !demo.IsDemo || demo.QuestionCount != 10 || demo.DurationMinutes != 60 || demo.ActiveAttempt != nil || demo.LatestAttempt != nil {
		t.Fatalf("unexpected demo summary: %+v", demo)
	}

	privatePath := "/api/exams/" + privateID.String()
	privateSettings := "/api/me/exams/" + privateID.String() + "/settings"
	settings := `{"durationMinutes":30,"backwardNavigation":false,"basicCalculator":true,"referenceSheet":true}`
	cases := []struct {
		method, path, body, code string
		cookie                   *http.Cookie
		status                   int
	}{
		{http.MethodGet, privatePath, "", "exam_not_found", other, http.StatusNotFound},
		{http.MethodPut, privateSettings, settings, "exam_not_found", other, http.StatusNotFound},
		{http.MethodPut, privateSettings, settings, "reference_sheet_unavailable", owner, http.StatusBadRequest},
		{http.MethodGet, "/api/exams/not-a-uuid", "", "invalid_exam_id", owner, http.StatusBadRequest},
		{http.MethodPut, "/api/me/exams/" + demo.ID + "/settings", `{"durationMinutes":0}`, "invalid_settings", owner, http.StatusBadRequest},
	}
	for _, test := range cases {
		got := decodeDashboardResponse[dashboardErrorResponse](t, dashboardRequest(a, test.method, test.path, test.body, test.cookie), test.status)
		if got.Error.Code != test.code {
			t.Errorf("%s %s: got %s, want %s", test.method, test.path, got.Error.Code, test.code)
		}
	}

	private := decodeDashboardResponse[dashboardExamDetail](t, dashboardRequest(a, http.MethodGet, privatePath, "", owner), http.StatusOK)
	if private.Course != nil || private.SourcePDF != nil || private.ReferenceSheetURL != nil ||
		private.Settings.ReferenceSheet || private.AvailableTools.ReferenceSheet || len(private.QuestionTypes) != 1 || private.QuestionTypes[0] != "short_answer" {
		t.Fatalf("unexpected private exam detail: %+v", private)
	}
	demoPath := "/api/exams/" + demo.ID
	before := decodeDashboardResponse[dashboardExamDetail](t, dashboardRequest(a, http.MethodGet, demoPath, "", owner), http.StatusOK)
	if before.SourcePDF == nil || before.ReferenceSheetURL == nil || !before.Settings.ReferenceSheet || len(before.QuestionTypes) != 2 {
		t.Fatalf("demo details are missing data: %+v", before)
	}

	settingsPath := "/api/me/exams/" + demo.ID + "/settings"
	saved := decodeDashboardResponse[dashboardSavedSettings](t, dashboardRequest(a, http.MethodPut, settingsPath, settings, owner), http.StatusOK)
	if saved.ExamID != demo.ID || saved.DurationMinutes != 30 || saved.BackwardNavigation {
		t.Fatalf("unexpected saved preferences: %+v", saved)
	}
	updated := strings.Replace(settings, "30", "90", 1)
	decodeDashboardResponse[dashboardSavedSettings](t, dashboardRequest(a, http.MethodPut, settingsPath, updated, owner), http.StatusOK)
	ownerDetail := decodeDashboardResponse[dashboardExamDetail](t, dashboardRequest(a, http.MethodGet, demoPath, "", owner), http.StatusOK)
	otherDetail := decodeDashboardResponse[dashboardExamDetail](t, dashboardRequest(a, http.MethodGet, demoPath, "", other), http.StatusOK)
	if ownerDetail.Settings.DurationMinutes != 90 || otherDetail.Settings.DurationMinutes != 60 {
		t.Fatal("expected independent preferences for each account")
	}
}

func TestDashboardAttemptSummariesAndExpiry(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	ownerID, owner := createDashboardAccount(t, a, "first@example.test")
	otherID, other := createDashboardAccount(t, a, "second@example.test")
	ctx := context.Background()
	var examID, questionID, activeID, expiredID pgtype.UUID
	if err := a.db.QueryRow(ctx, `
        SELECT exam.id, question.id FROM exams AS exam
        JOIN questions AS question ON question.exam_id = exam.id
        WHERE exam.is_demo AND question.position = 1
    `).Scan(&examID, &questionID); err != nil {
		t.Fatal(err)
	}
	insertAttempt := `
        INSERT INTO attempts (user_id, exam_id, current_question_id, current_question_entered_at, settings, started_at, deadline_at)
        VALUES ($1, $2, $3, now() + ($4::integer * interval '1 second'),
            '{"durationMinutes":60,"backwardNavigation":true,"basicCalculator":true,"referenceSheet":true}',
            now() + ($4::integer * interval '1 second'), now() + ($5::integer * interval '1 second'))
        RETURNING id
    `
	if err := a.db.QueryRow(ctx, insertAttempt, ownerID, examID, questionID, -600, 3000).Scan(&activeID); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRow(ctx, insertAttempt, otherID, examID, questionID, -7200, -3600).Scan(&expiredID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `
        INSERT INTO attempt_answers (attempt_id, exam_id, question_id, flagged, revision, time_spent_seconds)
        VALUES ($1, $2, $3, true, 2, 60)
    `, expiredID, examID, questionID); err != nil {
		t.Fatal(err)
	}

	settingsPath := "/api/me/exams/" + examID.String() + "/settings"
	settings := `{"durationMinutes":30,"backwardNavigation":false,"basicCalculator":true,"referenceSheet":false}`
	decodeDashboardResponse[dashboardSavedSettings](t, dashboardRequest(a, http.MethodPut, settingsPath, settings, owner), http.StatusOK)
	list := decodeDashboardResponse[dashboardExamList](t, dashboardRequest(a, http.MethodGet, "/api/exams", "", owner), http.StatusOK)
	item := list.Exams[0]
	if item.DurationMinutes != 30 || item.ActiveAttempt == nil || item.ActiveAttempt.ID != activeID.String() ||
		item.ActiveAttempt.Settings.DurationMinutes != 60 || item.LatestAttempt == nil || item.LatestAttempt.ID != activeID.String() {
		t.Fatalf("unexpected active attempt summary: %+v", item)
	}
	var status string
	if err := a.db.QueryRow(ctx, "SELECT status FROM attempts WHERE id = $1", expiredID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "in_progress" {
		t.Fatal("listing finalized another account's attempt")
	}

	for range 2 {
		list = decodeDashboardResponse[dashboardExamList](t, dashboardRequest(a, http.MethodGet, "/api/exams", "", other), http.StatusOK)
		item = list.Exams[0]
		if item.ActiveAttempt != nil || item.LatestAttempt == nil || item.LatestAttempt.ID != expiredID.String() ||
			item.LatestAttempt.Status != "submitted" || item.LatestAttempt.SubmittedAt == nil ||
			!item.LatestAttempt.SubmittedAt.Equal(item.LatestAttempt.DeadlineAt) {
			t.Fatalf("unexpected expired attempt summary: %+v", item)
		}
	}
	var seconds, revision int
	var flagged bool
	if err := a.db.QueryRow(ctx, `
        SELECT time_spent_seconds, revision, flagged FROM attempt_answers WHERE attempt_id = $1 AND question_id = $2
    `, expiredID, questionID).Scan(&seconds, &revision, &flagged); err != nil {
		t.Fatal(err)
	}
	if seconds != 3660 || revision != 2 || !flagged {
		t.Fatalf("expiry changed existing response data or counted time twice: seconds=%d revision=%d flagged=%v", seconds, revision, flagged)
	}
}
