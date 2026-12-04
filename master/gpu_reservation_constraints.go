package main

import (
	"database/sql"
	"fmt"
)

func initGPUReservationConstraints(
	tx *sql.Tx,
) error {

	for _, event := range []string{"INSERT", "UPDATE"} {

		name := "idx_gpu_reservation_guard_" + event

		statement := fmt.Sprintf(`
            CREATE TRIGGER IF NOT EXISTS %s

            BEFORE %s ON jobs

            WHEN NEW.status IN (
                'queued',
                'dispatched',
                'running'
            )

            BEGIN

                SELECT RAISE(
                    ABORT,
                    'invalid GPU reservation'
                )

                WHERE NEW.gpu_resource_id != ''
                AND (
                    NEW.type != 'inference'
                    OR NEW.worker_id != NEW.target_node_id
                );

                SELECT RAISE(
                    ABORT,
                    'GPU reservation conflict'
                )

                WHERE EXISTS (

                    SELECT 1
                    FROM jobs j

                    WHERE j.id != NEW.id

                    AND j.status IN (
                        'queued',
                        'dispatched',
                        'running'
                    )

                    AND (
                        j.worker_id IN (
                            NEW.worker_id,
                            NEW.target_node_id
                        )

                        OR j.target_node_id IN (
                            NEW.worker_id,
                            NEW.target_node_id
                        )
                    )

                    AND (
                        NEW.gpu_resource_id = ''
                        OR j.gpu_resource_id = ''
                        OR j.gpu_resource_id =
                            NEW.gpu_resource_id
                        OR j.worker_id != NEW.worker_id
                        OR j.target_node_id != NEW.target_node_id
                    )
                );

            END
        `, name, event)

		if _, err := tx.Exec(statement); err != nil {

			return fmt.Errorf(
				"GPU reservation guard %s: %w",
				event, err,
			)
		}
	}

	return nil
}
