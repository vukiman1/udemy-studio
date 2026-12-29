package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

func (server apiServer) GetLearningBackupStatus(ctx context.Context, _ gen.GetLearningBackupStatusRequestObject) (gen.GetLearningBackupStatusResponseObject, error) {
	status, err := server.deps.LearningBackup.Status(ctx)
	if err != nil {
		return nil, err
	}
	answer := gen.GetLearningBackupStatus200JSONResponse{LastBackupAt: status.LastBackupAt}
	if status.Failure != "" {
		answer.Failure = &status.Failure
	}
	return answer, nil
}

func (server apiServer) ListLearningBackups(ctx context.Context, _ gen.ListLearningBackupsRequestObject) (gen.ListLearningBackupsResponseObject, error) {
	backups, err := server.deps.LearningBackup.Backups(ctx)
	switch {
	case err == nil:
		return gen.ListLearningBackups200JSONResponse(toLearningBackups(backups)), nil
	case isGoogleConflict(err):
		return gen.ListLearningBackups409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case isGoogleFailure(err):
		return gen.ListLearningBackups502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	default:
		return nil, err
	}
}

func (server apiServer) RestoreLearningBackup(ctx context.Context, request gen.RestoreLearningBackupRequestObject) (gen.RestoreLearningBackupResponseObject, error) {
	restored, err := server.deps.LearningBackup.Restore(ctx, request.BackupId)
	switch {
	case err == nil:
		return gen.RestoreLearningBackup200JSONResponse{Lectures: restored.Lectures, Notes: restored.Notes}, nil
	case errors.Is(err, learningbackup.ErrBackupNotFound):
		return gen.RestoreLearningBackup404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	case errors.Is(err, learningbackup.ErrUnreadableBackup), errors.Is(err, learningbackup.ErrNewerBackup):
		return gen.RestoreLearningBackup422ApplicationProblemPlusJSONResponse{UnreadableBackupApplicationProblemPlusJSONResponse: unreadableBackup(err)}, nil
	case isGoogleConflict(err):
		return gen.RestoreLearningBackup409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case isGoogleFailure(err):
		return gen.RestoreLearningBackup502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	default:
		return nil, err
	}
}

func unreadableBackup(err error) gen.UnreadableBackupApplicationProblemPlusJSONResponse {
	return gen.UnreadableBackupApplicationProblemPlusJSONResponse(problem(http.StatusUnprocessableEntity, err.Error()))
}

func toLearningBackups(backups []learningbackup.ListedBackup) []gen.LearningBackup {
	listed := make([]gen.LearningBackup, 0, len(backups))
	for _, backup := range backups {
		listed = append(listed, gen.LearningBackup{
			Id:                 backup.ID,
			ModifiedAt:         backup.ModifiedAt,
			Lectures:           backup.Lectures,
			Notes:              backup.Notes,
			IsThisInstallation: backup.IsThisInstallation,
			IsSuggested:        backup.IsSuggested,
		})
	}
	return listed
}
