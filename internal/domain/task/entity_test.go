package task

import (
	"errors"
	"testing"
	"time"

	"bboard/internal/domain/user"
)

func TestTaskCancel(t *testing.T) {
	baseTime := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	assignedProfileID := int64(42)

	tests := []struct {
		name             string
		authorID         int64
		assignedMasterID *int64
		initialStatus    Status
		actorID          int64
		actorRole        user.Role
		wantErr          error
		wantStatus       Status
	}{
		{
			name:          "author cancels open task",
			authorID:      10,
			initialStatus: StatusOpen,
			actorID:       10,
			actorRole:     user.RoleUser,
			wantStatus:    StatusCanceled,
		},
		{
			name:             "author cancels in_progress task",
			authorID:         10,
			assignedMasterID: &assignedProfileID,
			initialStatus:    StatusInProgress,
			actorID:          10,
			actorRole:        user.RoleUser,
			wantStatus:       StatusCanceled,
		},
		{
			name:             "author cancels pending_completion task",
			authorID:         10,
			assignedMasterID: &assignedProfileID,
			initialStatus:    StatusPendingCompletion,
			actorID:          10,
			actorRole:        user.RoleUser,
			wantStatus:       StatusCanceled,
		},
		{
			name:          "stranger regular user cannot cancel open task",
			authorID:      10,
			initialStatus: StatusOpen,
			actorID:       20,
			actorRole:     user.RoleUser,
			wantErr:       ErrForbiddenAction,
			wantStatus:    StatusOpen,
		},
		{
			name:             "assigned master non-author with user role cannot cancel task",
			authorID:         10,
			assignedMasterID: &assignedProfileID,
			initialStatus:    StatusInProgress,
			actorID:          42,
			actorRole:        user.RoleUser,
			wantErr:          ErrForbiddenAction,
			wantStatus:       StatusInProgress,
		},
		{
			name:          "stranger with empty role cannot cancel task",
			authorID:      10,
			initialStatus: StatusOpen,
			actorID:       20,
			actorRole:     user.Role(""),
			wantErr:       ErrForbiddenAction,
			wantStatus:    StatusOpen,
		},
		{
			name:          "stranger with invalid role cannot cancel task",
			authorID:      10,
			initialStatus: StatusOpen,
			actorID:       20,
			actorRole:     user.Role("superadmin"),
			wantErr:       ErrForbiddenAction,
			wantStatus:    StatusOpen,
		},
		{
			name:          "non-positive actor id is forbidden even with moderator role",
			authorID:      10,
			initialStatus: StatusOpen,
			actorID:       0,
			actorRole:     user.RoleModerator,
			wantErr:       ErrForbiddenAction,
			wantStatus:    StatusOpen,
		},
		{
			name:          "moderator cancels foreign open task",
			authorID:      10,
			initialStatus: StatusOpen,
			actorID:       99,
			actorRole:     user.RoleModerator,
			wantStatus:    StatusCanceled,
		},
		{
			name:             "moderator cancels foreign in_progress task",
			authorID:         10,
			assignedMasterID: &assignedProfileID,
			initialStatus:    StatusInProgress,
			actorID:          99,
			actorRole:        user.RoleModerator,
			wantStatus:       StatusCanceled,
		},
		{
			name:             "admin cancels foreign pending_completion task",
			authorID:         10,
			assignedMasterID: &assignedProfileID,
			initialStatus:    StatusPendingCompletion,
			actorID:          100,
			actorRole:        user.RoleAdmin,
			wantStatus:       StatusCanceled,
		},
		{
			name:          "author cannot cancel completed task",
			authorID:      10,
			initialStatus: StatusCompleted,
			actorID:       10,
			actorRole:     user.RoleUser,
			wantErr:       ErrInvalidStatus,
			wantStatus:    StatusCompleted,
		},
		{
			name:          "moderator cannot cancel completed task",
			authorID:      10,
			initialStatus: StatusCompleted,
			actorID:       99,
			actorRole:     user.RoleModerator,
			wantErr:       ErrInvalidStatus,
			wantStatus:    StatusCompleted,
		},
		{
			name:          "author cannot cancel already canceled task",
			authorID:      10,
			initialStatus: StatusCanceled,
			actorID:       10,
			actorRole:     user.RoleUser,
			wantErr:       ErrInvalidStatus,
			wantStatus:    StatusCanceled,
		},
		{
			name:          "admin cannot cancel already canceled task",
			authorID:      10,
			initialStatus: StatusCanceled,
			actorID:       100,
			actorRole:     user.RoleAdmin,
			wantErr:       ErrInvalidStatus,
			wantStatus:    StatusCanceled,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tsk := &Task{
				ID:               1,
				AuthorID:         tc.authorID,
				AssignedMasterID: tc.assignedMasterID,
				Status:           tc.initialStatus,
				CreatedAt:        baseTime,
				UpdatedAt:        baseTime,
			}

			err := tsk.Cancel(tc.actorID, tc.actorRole)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Cancel() error = %v, want %v", err, tc.wantErr)
			}
			if tsk.Status != tc.wantStatus {
				t.Fatalf("Status = %q, want %q", tsk.Status, tc.wantStatus)
			}

			if tc.wantErr != nil {
				if !tsk.UpdatedAt.Equal(baseTime) {
					t.Fatalf("UpdatedAt changed on error: got %v, want %v", tsk.UpdatedAt, baseTime)
				}
			} else if !tsk.UpdatedAt.After(baseTime) {
				t.Fatalf("UpdatedAt was not updated on success: got %v, base %v", tsk.UpdatedAt, baseTime)
			}
		})
	}
}
