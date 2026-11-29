package extract

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// PrepareMedia processes direct uploads locally without generating a draft.
func (x *Extractor) PrepareMedia(ctx context.Context, files []File) (media.Prepared, error) {
	if x.prep == nil {
		return media.Prepared{}, &media.PrepareError{Code: media.CodeUnavailable}
	}
	input := make([]media.Input, len(files))
	for i, f := range files {
		input[i] = media.Input{Info: f.Info, Data: f.Data}
	}
	return x.prep.Prepare(ctx, input)
}
