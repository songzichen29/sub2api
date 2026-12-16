package qqcommunity

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestAnswerQualityReportScopeAndRunOwnership(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	s := Service{db: &database{raw: db, mysql: true}}
	c := Config{AppID: "123", Enabled: true, AllowedGroups: []string{"456"}}
	c.RuntimeChat.Enabled = true
	submit := func(body string) int {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/answer-quality", strings.NewReader(body))
		s.recordQuality(recorder, req, c)
		return recorder.Code
	}
	require.Equal(t, 400, submit(`{"id":3,"group_id":"789","run":"old","actual":"chat"}`))
	mock.ExpectExec("UPDATE qqc_review_cases .*status='running'").WithArgs("chat", "chat", "answer", "chat", "answer", "chat / 备 / backup", sqlmock.AnyArg(), "123", 3, "old", "456", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 0))
	require.Equal(t, 409, submit(`{"id":3,"group_id":"456","run":"old","actual":"chat","answer":"answer","model_route":"chat / 备 / backup"}`))
	mock.ExpectExec("INSERT INTO qqc_answer_feedback.*ON DUPLICATE KEY UPDATE").WillReturnResult(sqlmock.NewResult(1, 1))
	digest := strings.Repeat("1", 64)
	require.Equal(t, 204, submit(`{"turn":"`+digest+`","voter":"`+digest+`","group_id":"456","reason":"答非所问","question":"Q","answer":"A"}`))
	require.NoError(t, mock.ExpectationsWereMet())
}
