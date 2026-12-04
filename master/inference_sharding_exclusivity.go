package main

import (
	"database/sql"
	"fmt"
)

// Initial sharded execution requires Worker-wide
// exclusivity until group engine ownership is implemented.
func initShardingExclusivityConstraints(
	tx *sql.Tx,
) error {

	statements := []string{

		`CREATE TRIGGER IF NOT EXISTS
            shard_exclusive_member_insert

        BEFORE INSERT ON job_gpu_reservations

        BEGIN

            SELECT RAISE(
                ABORT,
                'sharded inference requires idle worker'
            )

            WHERE EXISTS (
                SELECT 1
                FROM jobs owner
                JOIN jobs other
                ON owner.id != other.id

                WHERE owner.id = NEW.job_id

                AND json_array_length(
                    CASE
                        WHEN json_valid(owner.inference_request)
                        THEN owner.inference_request
                        ELSE '{}'
                    END,
                    '$.shard_gpu_uuids'
                ) >= 2

                AND other.status IN (
                    'queued', 'dispatched', 'running'
                )

                AND (
                    other.worker_id = owner.worker_id
                    OR other.target_node_id = owner.worker_id
                )
            );

        END`,
	}

	for _, event := range []string{
		"INSERT", "UPDATE",
	} {

		statements = append(
			statements,

			fmt.Sprintf(`
                CREATE TRIGGER IF NOT EXISTS
                    shard_exclusive_job_%s

                BEFORE %s ON jobs

                WHEN NEW.status IN (
                    'queued', 'dispatched', 'running'
                )

                BEGIN

                    SELECT RAISE(
                        ABORT,
                        'sharded inference worker conflict'
                    )

                    WHERE EXISTS (
                        SELECT 1 FROM jobs other

                        WHERE other.id != NEW.id

                        AND other.status IN (
                            'queued',
                            'dispatched',
                            'running'
                        )

                        AND (
                            other.worker_id IN (
                                NEW.worker_id,
                                NEW.target_node_id
                            )

                            OR other.target_node_id IN (
                                NEW.worker_id,
                                NEW.target_node_id
                            )
                        )

                        AND (
                            COALESCE(
                                json_array_length(
                                    CASE
                                        WHEN json_valid(
                                            other.inference_request
                                        )
                                        THEN other.inference_request
                                        ELSE '{}'
                                    END,
                                    '$.shard_gpu_uuids'
                                ),
                                0
                            ) >= 2

                            OR COALESCE(
                                json_array_length(
                                    CASE
                                        WHEN json_valid(
                                            NEW.inference_request
                                        )
                                        THEN NEW.inference_request
                                        ELSE '{}'
                                    END,
                                    '$.shard_gpu_uuids'
                                ),
                                0
                            ) >= 2
                        )
                    );

                END
            `, event, event),
		)
	}

	for _, statement := range statements {

		if _, err := tx.Exec(statement); err != nil {
			return fmt.Errorf(
				"sharding exclusivity constraint: %w",
				err,
			)
		}
	}

	return nil
}
