package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestElasticProcessCleanupAlreadyEmpty(
	t *testing.T,
) {

	terminated := false

	err := confirmInferenceProcessGroupEmpty(
		context.Background(),

		func() error {

			terminated = true

			return nil
		},

		func() (uint32, error) {

			return 0, nil
		},

		time.Millisecond,
	)

	if err != nil || terminated {

		t.Fatalf(
			"unexpected empty-group behavior: %v",
			err,
		)
	}
}

func TestElasticProcessCleanupWaitsForDescendants(
	t *testing.T,
) {

	queries := 0
	terminations := 0

	ctx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)

	defer cancel()

	err := confirmInferenceProcessGroupEmpty(
		ctx,

		func() error {

			terminations++

			return nil
		},

		func() (uint32, error) {

			queries++

			switch queries {

			case 1, 2:
				return 2, nil

			case 3:
				return 1, nil

			default:
				return 0, nil
			}
		},

		time.Millisecond,
	)

	if err != nil ||
		terminations != 1 ||
		queries != 4 {

		t.Fatalf(
			"queries=%d terminations=%d err=%v",
			queries, terminations, err,
		)
	}
}

func TestElasticProcessCleanupRejectsUnconfirmed(
	t *testing.T,
) {

	modes := []string{
		"initial-query",
		"termination",
		"subsequent-query",
		"timeout",
	}

	for _, mode := range modes {

		t.Run(mode, func(t *testing.T) {

			queries := 0
			terminations := 0

			ctx, cancel := context.WithTimeout(
				context.Background(),
				25*time.Millisecond,
			)

			defer cancel()

			err := confirmInferenceProcessGroupEmpty(
				ctx,

				func() error {

					terminations++

					if mode == "termination" {

						return errors.New(
							"termination denied",
						)
					}

					return nil
				},

				func() (uint32, error) {

					queries++

					if mode == "initial-query" ||
						(mode == "subsequent-query" &&
							queries > 1) {

						return 0, errors.New(
							"accounting unavailable",
						)
					}

					return 1, nil
				},

				time.Millisecond,
			)

			if !errors.Is(
				err,
				errInferenceProcessCleanupUnconfirmed,
			) {

				t.Fatalf(
					"unconfirmed cleanup accepted: %v",
					err,
				)
			}

			if terminations != 1 {

				t.Fatalf(
					"unexpected termination count: %d",
					terminations,
				)
			}
		})
	}
}
