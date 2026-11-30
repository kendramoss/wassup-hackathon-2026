// Original files to an editable draft: POST /v1/sources (multipart, signed-in
// or API-key authority through the proxy), then POST /v1/sources/{id}/extract.
// There is no other path from a picked file: a failure of either step is the
// caller's error, never a retry through the older importers or the media
// route. The file names stay in the browser (the server reads bytes only).
import { api, type SourceDraft } from "./api/client";
import { sourceReference } from "./privacy-source";

export async function draftFromFiles(files: File[], opts: { name?: string; /* only a family the user chose or cloned, never the untouched default */ family?: string; /* a default to group by, never a choice */ familyHint?: string; signal?: AbortSignal } = {}): Promise<SourceDraft> {
  const form = new FormData();
  files.forEach((f, i) => form.append("file", f, `upload-${i + 1}`));
  if (opts.name) form.append("name", opts.name);
  if (opts.family) form.append("family", opts.family);
  else if (opts.familyHint) form.append("family_hint", opts.familyHint);
  const uploaded = await api.uploadSourceFiles(form, opts.signal);
  const source = sourceReference(uploaded);
  if (!source) throw new Error("The upload came back without a usable reference. Try again.");
  const draft = await api.extractSource(source, opts.signal);
  if (!draft?.product) throw new Error("No readable product was found in these files.");
  // The draft carries its own reference; the prepared source stands in when it does not.
  return sourceReference(draft) ? draft : { ...draft, source_id: source, expires_at: uploaded.expires_at };
}
