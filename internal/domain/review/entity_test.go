package review

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNewCustomerReview(t *testing.T) {
	baseTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		taskID       int64
		authorUserID int64
		customerID   int64
		rating       int
		comment      string
		wantErr      error
		wantComment  string
	}{
		{
			name:         "valid review trims comment",
			taskID:       1,
			authorUserID: 10,
			customerID:   20,
			rating:       5,
			comment:      "  Отличный заказчик  ",
			wantComment:  "Отличный заказчик",
		},
		{
			name:         "empty comment is allowed",
			taskID:       1,
			authorUserID: 10,
			customerID:   20,
			rating:       3,
		},
		{
			name:         "zero task id",
			authorUserID: 10,
			customerID:   20,
			rating:       5,
			wantErr:      ErrInvalidTaskID,
		},
		{
			name:       "zero author id",
			taskID:     1,
			customerID: 20,
			rating:     5,
			wantErr:    ErrInvalidAuthorID,
		},
		{
			name:         "zero customer id",
			taskID:       1,
			authorUserID: 10,
			rating:       5,
			wantErr:      ErrInvalidCustomerID,
		},
		{
			name:         "self review is not allowed",
			taskID:       1,
			authorUserID: 10,
			customerID:   10,
			rating:       5,
			wantErr:      ErrSelfCustomerReviewNotAllowed,
		},
		{
			name:         "rating below range",
			taskID:       1,
			authorUserID: 10,
			customerID:   20,
			rating:       0,
			wantErr:      ErrInvalidRating,
		},
		{
			name:         "rating above range",
			taskID:       1,
			authorUserID: 10,
			customerID:   20,
			rating:       6,
			wantErr:      ErrInvalidRating,
		},
		{
			name:         "comment too long",
			taskID:       1,
			authorUserID: 10,
			customerID:   20,
			rating:       5,
			comment:      strings.Repeat("а", MaxReviewCommentLength+1),
			wantErr:      ErrCommentTooLong,
		},
		{
			name:         "comment exactly at limit",
			taskID:       1,
			authorUserID: 10,
			customerID:   20,
			rating:       5,
			comment:      strings.Repeat("а", MaxReviewCommentLength),
			wantComment:  strings.Repeat("а", MaxReviewCommentLength),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rev, err := NewCustomerReview(tc.taskID, tc.authorUserID, tc.customerID, tc.rating, tc.comment)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("NewCustomerReview() error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if rev.Comment != tc.wantComment {
				t.Fatalf("Comment = %q, want %q", rev.Comment, tc.wantComment)
			}
			if !rev.CreatedAt.After(baseTime) || !rev.UpdatedAt.After(baseTime) {
				t.Fatalf("timestamps were not set: created=%v updated=%v", rev.CreatedAt, rev.UpdatedAt)
			}
			if rev.CustomerUserID != tc.customerID || rev.AuthorUserID != tc.authorUserID {
				t.Fatalf("ids were not preserved: author=%d customer=%d", rev.AuthorUserID, rev.CustomerUserID)
			}
		})
	}
}

func TestCustomerReviewUpdate(t *testing.T) {
	baseTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		actorID   int64
		rating    int
		comment   string
		wantErr   error
		wantValid bool
	}{
		{name: "author updates review", actorID: 10, rating: 4, comment: "Нормально", wantValid: true},
		{name: "stranger cannot update", actorID: 99, rating: 4, comment: "x", wantErr: ErrForbiddenReview},
		{name: "rating below range", actorID: 10, rating: 0, comment: "x", wantErr: ErrInvalidRating},
		{name: "rating above range", actorID: 10, rating: 6, comment: "x", wantErr: ErrInvalidRating},
		{name: "comment too long", actorID: 10, rating: 4, comment: strings.Repeat("б", MaxReviewCommentLength+1), wantErr: ErrCommentTooLong},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rev := &CustomerReview{
				ID:             1,
				TaskID:         2,
				AuthorUserID:   10,
				CustomerUserID: 20,
				Rating:         5,
				Comment:        "старый",
				CreatedAt:      baseTime,
				UpdatedAt:      baseTime,
			}

			err := rev.Update(tc.actorID, tc.rating, tc.comment)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Update() error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if !rev.UpdatedAt.Equal(baseTime) {
					t.Fatalf("UpdatedAt changed on error: got %v, want %v", rev.UpdatedAt, baseTime)
				}
				return
			}
			if rev.Comment != strings.TrimSpace(tc.comment) {
				t.Fatalf("Comment = %q, want %q", rev.Comment, strings.TrimSpace(tc.comment))
			}
			if rev.Rating != tc.rating {
				t.Fatalf("Rating = %d, want %d", rev.Rating, tc.rating)
			}
			if !rev.UpdatedAt.After(baseTime) {
				t.Fatalf("UpdatedAt was not updated on success: got %v, base %v", rev.UpdatedAt, baseTime)
			}
		})
	}
}

// TestReviewCommentLengthLimit проверяет единый лимит комментария для отзывов об исполнителях.
func TestReviewCommentLengthLimit(t *testing.T) {
	tooLong := strings.Repeat("в", MaxReviewCommentLength+1)
	atLimit := strings.Repeat("г", MaxReviewCommentLength)

	if _, err := NewReview(1, 2, 3, 5, tooLong); !errors.Is(err, ErrCommentTooLong) {
		t.Fatalf("NewReview() error = %v, want %v", err, ErrCommentTooLong)
	}

	rev, err := NewReview(1, 2, 3, 5, atLimit)
	if err != nil {
		t.Fatalf("NewReview() unexpected error: %v", err)
	}
	if err := rev.Update(3, 4, tooLong); !errors.Is(err, ErrCommentTooLong) {
		t.Fatalf("Update() error = %v, want %v", err, ErrCommentTooLong)
	}
	if err := rev.Update(3, 4, atLimit); err != nil {
		t.Fatalf("Update() unexpected error: %v", err)
	}
}
