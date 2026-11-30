package extract

import (
	"context"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// PrepareMedia processes direct uploads locally without generating a draft.
// Spreadsheets (CSV, .xlsx) are read and rendered here with no OCR runtime;
// images and PDFs go to the local OCR preparer. Original bytes never reach a
// model.
func (x *Extractor) PrepareMedia(ctx context.Context, files []File) (media.Prepared, error) {
	for _, f := range files {
		if isSheet(f.Info) {
			return x.prepareMixed(ctx, files)
		}
	}
	if x.prep == nil {
		return media.Prepared{}, &media.PrepareError{Code: media.CodeUnavailable}
	}
	input := make([]media.Input, len(files))
	for i, f := range files {
		input[i] = media.Input{Info: f.Info, Data: f.Data}
	}
	return x.prep.Prepare(ctx, input)
}
