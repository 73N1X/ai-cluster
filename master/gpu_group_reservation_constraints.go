package main

import (
	"database/sql"
	"fmt"
)

func initGPUGroupReservationConstraints(
	tx *sql.Tx,
) error {

	statements := []string{

		// Additional members may only be attached to
		// queued, physically scoped inference jobs.
		`CREATE TRIGGER IF NOT EXISTS
            gpu_group_member_insert_guard

        BEFORE INSERT ON job_gpu_reservations

        BEGIN

            SELECT RAISE(ABORT, 'invalid GPU group owner')

            WHERE NOT EXISTS (
                SELECT 1 FROM jobs owner

                WHERE owner.id = NEW.job_id
                AND owner.type = 'inference'
                AND owner.status = 'queued'
                AND owner.worker_id = owner.target_node_id
                AND owner.gpu_resource_id != ''
                AND owner.gpu_resource_id != NEW.resource_id
            );

            SELECT RAISE(ABORT, 'invalid GPU group resource')

            WHERE NEW.resource_id = '';

            SELECT RAISE(ABORT, 'GPU group size exceeded')

            WHERE (
                SELECT COUNT(*)
                FROM job_gpu_reservations
                WHERE job_id = NEW.job_id
            ) >= 7;

            SELECT RAISE(ABORT, 'GPU group reservation conflict')

            WHERE EXISTS (
                SELECT 1
                FROM jobs owner
                JOIN jobs other

                ON other.id != owner.id

                WHERE owner.id = NEW.job_id

                AND other.status IN (
                    'queued', 'dispatched', 'running'
                )

                AND (
                    other.worker_id = owner.worker_id
                    OR other.target_node_id = owner.worker_id
                )

                AND (
                    other.gpu_resource_id = ''
                    OR other.gpu_resource_id = NEW.resource_id
                    OR other.worker_id != owner.worker_id
                    OR other.target_node_id != owner.worker_id

                    OR EXISTS (
                        SELECT 1
                        FROM job_gpu_reservations member
                        WHERE member.job_id = other.id
                        AND member.resource_id = NEW.resource_id
                    )
                )
            );

        END`,

		// Group identities must not be modified.
		`CREATE TRIGGER IF NOT EXISTS
            gpu_group_member_update_guard

        BEFORE UPDATE ON job_gpu_reservations

        BEGIN
            SELECT RAISE(
                ABORT, 'GPU group membership is immutable'
            );
        END`,

		// A live group cannot lose one of its reservations.
		`CREATE TRIGGER IF NOT EXISTS
            gpu_group_member_delete_guard

        BEFORE DELETE ON job_gpu_reservations

        WHEN EXISTS (
            SELECT 1 FROM jobs

            WHERE id = OLD.job_id

            AND status IN (
                'queued', 'dispatched', 'running'
            )
        )

        BEGIN
            SELECT RAISE(
                ABORT, 'cannot release active GPU group member'
            );
        END`,

		// Preserve the identity of jobs with group members.
		`CREATE TRIGGER IF NOT EXISTS
            gpu_group_owner_update_guard

        BEFORE UPDATE ON jobs

        WHEN EXISTS (
            SELECT 1
            FROM job_gpu_reservations
            WHERE job_id = OLD.id
        )

        BEGIN

            SELECT RAISE(
                ABORT, 'GPU group owner identity changed'
            )

            WHERE NEW.id != OLD.id
            OR NEW.type != OLD.type
            OR NEW.worker_id != OLD.worker_id
            OR NEW.target_node_id != OLD.target_node_id
            OR NEW.gpu_resource_id != OLD.gpu_resource_id;

            SELECT RAISE(
                ABORT, 'cannot reactivate completed GPU group'
            )

            WHERE OLD.status NOT IN (
                'queued', 'dispatched', 'running'
            )

            AND NEW.status IN (
                'queued', 'dispatched', 'running'
            );

        END`,

		`CREATE TRIGGER IF NOT EXISTS
            gpu_group_owner_delete_guard

        BEFORE DELETE ON jobs

        WHEN OLD.status IN (
            'queued', 'dispatched', 'running'
        )

        AND EXISTS (
            SELECT 1
            FROM job_gpu_reservations
            WHERE job_id = OLD.id
        )

        BEGIN
            SELECT RAISE(
                ABORT, 'cannot delete active GPU group'
            );
        END`,

		// Also clean up history when foreign-key
		// enforcement is disabled on a connection.
		`CREATE TRIGGER IF NOT EXISTS
            gpu_group_owner_delete_cleanup

        AFTER DELETE ON jobs

        BEGIN
            DELETE FROM job_gpu_reservations
            WHERE job_id = OLD.id;
        END`,
	}

	for _, event := range []string{"INSERT", "UPDATE"} {

		statements = append(
			statements,

			fmt.Sprintf(`
                CREATE TRIGGER IF NOT EXISTS
                    gpu_group_job_conflict_%s

                BEFORE %s ON jobs

                WHEN NEW.status IN (
                    'queued', 'dispatched', 'running'
                )

                BEGIN

                    SELECT RAISE(
                        ABORT,
                        'GPU group reservation conflict'
                    )

                    WHERE EXISTS (
                        SELECT 1

                        FROM job_gpu_reservations member

                        JOIN jobs owner
                        ON owner.id = member.job_id

                        WHERE owner.id != NEW.id

                        AND owner.status IN (
                            'queued',
                            'dispatched',
                            'running'
                        )

                        AND (
                            owner.worker_id IN (
                                NEW.worker_id,
                                NEW.target_node_id
                            )

                            OR owner.target_node_id IN (
                                NEW.worker_id,
                                NEW.target_node_id
                            )
                        )

                        AND (
                            NEW.gpu_resource_id = ''
                            OR NEW.gpu_resource_id =
                                member.resource_id

                            OR owner.worker_id != NEW.worker_id
                            OR owner.target_node_id !=
                                NEW.target_node_id
                        )
                    );

                END
            `, event, event),
		)
	}

	for _, statement := range statements {

		if _, err := tx.Exec(statement); err != nil {

			return fmt.Errorf(
				"GPU group reservation constraint: %w",
				err,
			)
		}
	}

	return nil
}
