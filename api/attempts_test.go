package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAttemptPlayerLifecycle(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	_, owner := createDashboardAccount(t, a, "player@example.test")
	_, other := createDashboardAccount(t, a, "other-player@example.test")
	mux := http.NewServeMux()
	a.registerDashboardRoutes(mux)
	a.registerAttemptRoutes(mux)
	call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Idempotency-Key", "start-cs101")
		req.AddCookie(cookie)
		result := httptest.NewRecorder()
		mux.ServeHTTP(result, req)
		return result
	}
	start := "/api/exams/00000000-0000-4000-8000-000000000101/attempts"
	player := decodeDashboardResponse[playerState](t, call("POST", start, "", owner), 201)
	if len(player.Questions) != 10 || player.Questions[0].Solution != nil {
		t.Fatalf("unexpected active question data: %+v", player)
	}
	if duplicate := decodeDashboardResponse[playerState](t, call("POST", start, "", owner), 200); duplicate.ID != player.ID {
		t.Fatal("a repeated start must resume the same attempt")
	}
	path := "/api/attempts/" + player.ID
	decodeDashboardResponse[dashboardErrorResponse](t, call("GET", path, "", other), 404)
	decodeDashboardResponse[dashboardErrorResponse](t, call("GET", path+"/review", "", owner), 409)
	question := player.Questions[0]
	payload, _ := json.Marshal(map[string]any{"expectedRevision": 0, "response": attemptResponse{Value: question.Choices[0].ID, Flagged: true}})
	decodeDashboardResponse[map[string]any](t, call("PUT", path+"/answers/"+question.ID, string(payload), owner), 200)
	decodeDashboardResponse[dashboardErrorResponse](t, call("PUT", path+"/answers/"+question.ID, string(payload), owner), 409)
	navigation, _ := json.Marshal(map[string]string{"targetQuestionId": player.Questions[1].ID})
	moved := decodeDashboardResponse[playerState](t, call("POST", path+"/navigation", string(navigation), owner), 200)
	if moved.CurrentQuestionID != player.Questions[1].ID {
		t.Fatal("navigation did not persist")
	}
	submitted := decodeDashboardResponse[playerState](t, call("POST", path+"/submit", "", owner), 200)
	if submitted.Status != "submitted" || submitted.Questions[0].Solution == nil || submitted.Questions[0].Answer == nil || !submitted.Questions[0].Answer.Flagged {
		t.Fatal("submission must include saved responses and available solutions")
	}
	decodeDashboardResponse[playerState](t, call("GET", path+"/review", "", owner), 200)
	decodeDashboardResponse[dashboardErrorResponse](t, call("PUT", path+"/answers/"+question.ID, string(payload), owner), 409)
}
