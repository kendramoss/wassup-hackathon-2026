package main

import (
	"context"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

type unavailablePreparer struct{}

func (unavailablePreparer) Prepare(context.Context, []media.Input) (media.Prepared, error) {
	return media.Prepared{}, &media.PrepareError{Code: media.CodeUnavailable}
}
