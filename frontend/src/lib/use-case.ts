"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { ACCESS_STALE, api, type CaseResponse } from "./api/client";
import { localEntry, pickLocal } from "./case-local";
import { recallCase, rememberCase } from "./privacy-memory";
import { peek, put } from "./page-cache";

// The last copy of each case this tab has seen, so a step switch shows the
// case at once and refreshes it quietly (4 Dec). A full reload starts empty.
const cacheKey = (id: string) => `case:${id}`;
const cached = (id: string): CaseResponse | null => {
  const c = peek<CaseResponse>(cacheKey(id));
  return c ? (c.pinned ? readLocal(c) : c) : null;
};

// Pinned demos are read-only for visitors (backend D57): plan, scenarios,
// compare, watch and ask answer but don't save. This tab keeps the latest
// state a screen produced for a demo, so a result doesn't vanish when the
// next screen loads the case again. Per tab, for this visit only.
function readLocal(server: CaseResponse): CaseResponse {
  const value = server.id ? recallCase(server.id) : undefined;
  return value ? pickLocal(server, value) : server;
}

function writeLocal(c: CaseResponse, base: string | null | undefined) {
  if (c.id && c.pinned) rememberCase(c.id, localEntry(c, base));
}

// Loads one case and lets a screen replace it after a mutation.
export function useCase(id: string) {
  const [data, setState] = useState<CaseResponse | null>(() => cached(id));
  const [error, setError] = useState<unknown>(null);
  // The server's updated_at for this case, so a kept demo copy is tied to it.
  const base = useRef<string | null | undefined>(undefined);
  const fetchCase = useCallback(
    () =>
      api.getCase(id).then((c) => {
        base.current = c.updated_at;
        put(cacheKey(id), c);
        setState(c.pinned ? readLocal(c) : c);
      }, setError),
    [id],
  );
  useEffect(() => {
    fetchCase();
  }, [fetchCase]);
  // A write was refused (403): the case or the caller's role may have changed,
  // so show what the server says now. One read at a time; a GET never raises
  // this, so it cannot loop.
  useEffect(() => {
    if (typeof window === "undefined") return;
    let reading = false;
    const stale = () => {
      if (reading) return;
      reading = true;
      fetchCase().finally(() => {
        reading = false;
      });
    };
    window.addEventListener(ACCESS_STALE, stale);
    return () => window.removeEventListener(ACCESS_STALE, stale);
  }, [fetchCase]);
  const reload = useCallback(() => {
    setError(null);
    fetchCase();
  }, [fetchCase]);
  const setData = useCallback((next: CaseResponse | null | ((d: CaseResponse | null) => CaseResponse | null)) => {
    setState((d) => {
      const c = typeof next === "function" ? next(d) : next;
      if (c) {
        writeLocal(c, base.current ?? c.updated_at);
        if (!c.pinned) put(cacheKey(id), c);
      }
      return c;
    });
  }, [id]);
  return { data, error, reload, setData };
}

export function caseTitle(c: CaseResponse | null): string {
  if (!c) return "Loading…";
  return c.display_name || c.product?.name || (c.facts ?? "").split(/\s+/).slice(0, 6).join(" ") + "…";
}
