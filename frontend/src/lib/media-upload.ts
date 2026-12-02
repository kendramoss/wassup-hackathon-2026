// Import from an image or scanned document: which path a picked file takes,
// the limits the API enforces (POST /v1/sources), and how far
// a large photo is scaled down before it is sent. Pure, so node:test can
// check it; the canvas work lives in the component.

// The API's limits (backend/internal/media). The server checks them again
// from the bytes; these only let the page say so before uploading.
export const MEDIA_MAX_FILES = 4;
export const MEDIA_MAX_BYTES = 8 << 20;

// A photo larger than this, in bytes or on its longest side, is re-encoded
// as a JPEG with its longest side at SCALE_TO before upload. A phone photo
// is ~12 MP and several MB; 3,072 px keeps a printed BOM legible.
export const SCALE_ABOVE_BYTES = 3 << 20;
export const SCALE_ABOVE_SIDE = 4096;
export const SCALE_TO = 3072;

export type Route = "source";

// A spreadsheet is at most 5 MiB (the server enforces it again, with the
// 10 sheets-and-pages limit, from the bytes).
export const SPREADSHEET_MAX_BYTES = 5 << 20;

const imageTypes = new Set(["image/png", "image/jpeg", "image/webp"]);
const imageExt = /\.(png|jpe?g|webp)$/i;
const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";
// Suffixes that can never be read: said before the upload. Any other name is
// left to the server, which recognises files by their bytes, never their names.
const unreadableExt = /\.(xls|xlsm|xlsb|xltx|xltm|ods|numbers|docx?|gif|heic|heif|svg|tiff?|bmp|zip|txt|json)$/i;

export function isImage(f: { name: string; type: string }): boolean {
  return imageTypes.has(f.type) || imageExt.test(f.name);
}

export function isPdf(f: { name: string; type: string }): boolean {
  return f.type === "application/pdf" || /\.pdf$/i.test(f.name);
}

export function isSpreadsheet(f: { name: string; type: string }): boolean {
  return f.type === "text/csv" || f.type === xlsxType || /\.(csv|xlsx)$/i.test(f.name);
}

// routeFor checks the picked files against what POST /v1/sources takes: one to
// four CSV, .xlsx, PDF, PNG, JPEG or WebP files in any mix, a spreadsheet at
// most 5 MiB. Every supported file takes the one source path ("source"); the
// message says why a pick cannot.
export function routeFor(files: { name: string; type: string; size: number }[]): { route: Route } | { error: string } {
  if (files.length === 0) return { error: "Pick a file." };
  // An empty file has nothing to read; the server would only refuse it (#1278).
  const empty = files.find((x) => x.size === 0);
  if (empty) return { error: `${empty.name} is empty. Check that it was saved, then pick it again.` };
  if (files.some((x) => x.type.startsWith("image/") && !isImage(x))) return { error: "Images can be PNG, JPEG or WebP. Save or screenshot it as one of those." };
  if (files.some((x) => unreadableExt.test(x.name))) return { error: "These files can be CSV, Excel (.xlsx), PDF, PNG, JPEG or WebP. Save macro-enabled or older Excel files as .xlsx." };
  if (files.length > MEDIA_MAX_FILES) return { error: `Pick at most ${MEDIA_MAX_FILES} files at once.` };
  const sheet = files.find((x) => isSpreadsheet(x) && x.size > SPREADSHEET_MAX_BYTES);
  if (sheet) return { error: `A spreadsheet can be at most ${SPREADSHEET_MAX_BYTES >> 20} MB; this one is ${(sheet.size / (1 << 20)).toFixed(1)} MB.` };
  return { route: "source" };
}

// tooLarge says whether files together pass the API's size limit.
export function tooLarge(files: { size: number }[]): string | null {
  const total = files.reduce((n, f) => n + f.size, 0);
  return total > MEDIA_MAX_BYTES ? `These files are ${(total / (1 << 20)).toFixed(1)} MB together; the limit is ${MEDIA_MAX_BYTES >> 20} MB. Send fewer pages or smaller images.` : null;
}

// scaledSize is the size to re-encode an image at, or null to send it as is.
export function scaledSize(width: number, height: number, bytes: number): { width: number; height: number } | null {
  const longest = Math.max(width, height);
  if (longest <= 0) return null;
  if (bytes <= SCALE_ABOVE_BYTES && longest <= SCALE_ABOVE_SIDE) return null;
  if (longest <= SCALE_TO) return null; // big in bytes only: re-encoding at the same size would not help much
  const k = SCALE_TO / longest;
  return { width: Math.max(1, Math.round(width * k)), height: Math.max(1, Math.round(height * k)) };
}

// mediaBanner is the note above the parts editor after a media draft.
export function mediaBanner(simulated: boolean | undefined, sheet?: boolean, scan?: boolean): string {
  if (sheet) return "Read from your spreadsheet, column by column. Check the parts before you continue.";
  if (scan) return "Read from your document's table, row by row. Fill in any empty cells before you continue.";
  return simulated
    ? "Simulated draft from the local fake model. It did not read your file; the rows are a fixed example."
    : "Read from your image or scan by AI. Check every part, country and group against the document before you continue.";
}
