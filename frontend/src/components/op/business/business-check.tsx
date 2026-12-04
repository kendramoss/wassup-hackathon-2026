"use client";

// The business view's first step (/business/check, #893; canvas mock "Check
// a product", option A). Two short steps in plain words: the product and
// the country it is imported into, then the main parts and where it is put
// together. "Check my product" runs the same predict as the full form
// (/cases/new) and opens the answer. A parts list file dropped beside the
// form (CSV, Excel, PDF) fills it in with the same import as the full form,
// and while the list is unchanged the check sends the whole imported product
// (plants, steps, family, money), as the technical page does. The full form
// stays one link away for anything more (dates, photos and scans, plants).
//
// The step lives in the URL (?step=2) and the draft in sessionStorage, so
// Back returns to step 1 and a refresh keeps what was typed (#929). Focus
// moves to each step's heading (#928). Countries are matched to the list,
// and each problem is shown beside its field (#933).
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { copy } from "@/lib/copy";
import { getTask, retryTask, startTask, updateTask, useTask } from "@/lib/task-queue";
import { useEffect, useId, useLayoutEffect, useRef, useState, useSyncExternalStore, type ClipboardEvent, type FormEvent, type KeyboardEvent } from "react";
import { api, ApiError, unavailableMessage, streamPredict, type Component, type ImportResponse, type PredictRequest, type PredictStage } from "@/lib/api/client";
import { predictBody } from "@/lib/product-facts-reconcile";
import { nameFromFile } from "@/lib/product-name";
import { families, familyName } from "@/lib/families";
import { partGroup, partSteps } from "@/lib/part-groups";
import { isSigninRequired, canCreate } from "@/lib/roles";
import { useWorkspaceRole } from "@/lib/use-role";
import type { MarketCode } from "@/lib/market";
import { put } from "@/lib/page-cache";
import { allCountries } from "@/lib/countries";
import { matchCountry, matchedAs, severalCountries, suggestCountry } from "@/lib/country-match";
import { pasteIntoParts, type PasteField } from "@/lib/paste-parts";
import { BusinessBar } from "./business-bar";
import { useSignedIn } from "../sign-in";
import { BomDrop } from "./business-bom-drop";
import { acceptAll, type PartsSuggestions } from "../parts-hts";
import "./business.css";

// The countries a product can be checked for, by region (#945, canvas
// Y-Step1), with what each gets today in plain words (copy.market.summary).
// Several can be ticked: each gets its own check, run at the same time.
type Choice = { code: MarketCode; name: string; what: string };
const regions: { name: string; items: Choice[] }[] = [
  {
    name: "North America",
    items: [
      { code: "us", name: "United States", what: "Full check, with the import tax and changes that could lower it" },
      { code: "ca", name: "Canada", what: "Rules check. Add the tariff (HS) codes of the parts for a sure answer" },
      { code: "mx", name: "Mexico", what: "Rules check. Add the tariff (HS) codes of the parts for a sure answer" },
    ],
  },
  {
    name: "Europe",
    items: [
      { code: "eu", name: "European Union", what: "Rules check, some goods only. Add tariff (HS) codes for a sure answer" },
      { code: "uk", name: "United Kingdom", what: "Rules check, some goods only. Add tariff (HS) codes for a sure answer" },
    ],
  },
  {
    name: "Asia and Pacific",
    items: [
      { code: "kr", name: "South Korea", what: "Rules check. Add the tariff (HS) codes of the parts for a sure answer" },
      { code: "au", name: "Australia", what: "Rules check. Add the tariff (HS) codes of the parts for a sure answer" },
    ],
  },
];
const choices = regions.flatMap((r) => r.items);
const marketCodes = new Set<string>(choices.map((m) => m.code));
export const marketName = (code: string) => choices.find((m) => m.code === code)?.name ?? code;
// Ticked countries in the list's order, the United States first.
const ordered = (xs: MarketCode[]) => choices.map((m) => m.code).filter((c) => xs.includes(c));

// Limits (#935): the API takes a display name up to 200 characters; parts
// have no API cap, so 40 keeps the page and the request reasonable.
const NAME_MAX = 120;
const PART_MAX = 120;
const PARTS_MAX = 40;

// The message for a country that is not on the list: a close typo names the
// country it likely means (#1204).
const notListed = (typed: string) => {
  if (severalCountries(typed)) return "Pick one country. If the part comes from both, add it twice, one row per country.";
  const meant = suggestCountry(typed);
  return meant ? `Not on the list. Did you mean ${meant}?` : "Choose a country from the list.";
};

// Country matching and typo suggestions live in lib/country-match (#1204).
export { matchCountry } from "@/lib/country-match";

// The backend's steps (D71) in plain words, in the order they run (#930).
const STAGES: { name: PredictStage["name"]; text: string }[] = [
  { name: "router", text: "Checking which rules apply" },
  { name: "precedents", text: "Finding past Customs decisions on similar products" },
  { name: "engine", text: "Comparing your parts with those decisions" },
  { name: "clarify", text: "Checking what Customs may ask about" },
];

// group: the production step picked by hand; "" is "not sure", absent
// is the step the part's name points to (#1243).
type Part = { name: string; country: string; hs?: string; group?: string };
// A tariff (HS) code as the server takes it: a 4-digit heading up to a
// 10-digit code, with or without dots (#1183).
const HS_RE = /^[0-9]{4}(?:[. ]?[0-9]{2}){0,3}$/;
// "HS 8516.79" and "8516-79" are common ways to write a code (#1252).
const hsClean = (v: string | undefined) => (v ?? "").trim().replace(/^hs\s*:?\s*/i, "").replace(/-/g, ".");
const hsOk = (v: string | undefined) => !v?.trim() || HS_RE.test(hsClean(v));
const hsProblem = (v: string | undefined, example: string) =>
  hsClean(v).replace(/\D/g, "").length > 10 ? "A tariff code has at most 10 digits." : `Write the code as digits, for example ${example}.`;
// An imported parts list: what the file gave, and the table it filled in.
// While the table still matches, the check sends the file's own product.
// familyGuessed: the server guessed the family (family_source "ai", #1159),
// so the page says it is a guess.
type Bom = { source_id?: string; expires_at?: string; file: string; product: ImportResponse["product"]; family: string; familyGuessed?: boolean; economics?: ImportResponse["economics"]; parts: Part[]; assembly: string };
type Draft = { name: string; markets: MarketCode[]; parts: Part[]; assembly: string; productHs?: string; family?: string; bom?: Bom | null };
type Run = { code: MarketCode; state: "checking" | "done" | "failed" };
type Errors = Record<string, string>;
const blank = (): Part => ({ name: "", country: "" });
const today = () => new Date().toISOString().slice(0, 10);
const DRAFT_KEY = "unde.business-check.draft";
// A check that was sent and has not come back yet (#1248): kept apart from
// the draft, so a refresh or a reloaded tab can find its saved answers
// instead of losing them or running the check twice.
const RUNNING_KEY = "unde.business-check.running";
const RUNNING_MS = 3 * 60 * 1000;
type Running = { startedAt: number; name: string; count: number };
function readRunning(now = Date.now()): Running | null {
  try {
    const r = JSON.parse(sessionStorage.getItem(RUNNING_KEY) ?? "null") as Running | null;
    if (!r || typeof r.startedAt !== "number" || typeof r.name !== "string") return null;
    if (now - r.startedAt > RUNNING_MS) {
      sessionStorage.removeItem(RUNNING_KEY);
      return null;
    }
    return { startedAt: r.startedAt, name: r.name, count: Math.max(1, Number(r.count) || 1) };
  } catch {
    return null;
  }
}
// A reload or a closed tab aborts the requests still open, and they fail as
// the page goes. The check goes on in the backend, so the record stays for
// the next load to find (#1277). pageshow: a page back from the cache.
let leaving = false;
let watching = false;
function watchLeaving() {
  if (watching || typeof window === "undefined" || typeof window.addEventListener !== "function") return;
  watching = true;
  const mark = (e?: Event) => {
    if (e?.type === "pagehide" || e?.type === "beforeunload") leaving = true;
    else if (e?.type === "pageshow") leaving = false;
  };
  for (const t of ["beforeunload", "pagehide", "pageshow"]) window.addEventListener(t, mark);
}
const startRunning = (name: string, count: number) => {
  watchLeaving();
  setRunning({ startedAt: Date.now(), name, count });
};
const setRunning = (r: Running | null) => {
  if (!r && leaving) return;
  try {
    if (r) sessionStorage.setItem(RUNNING_KEY, JSON.stringify(r));
    else sessionStorage.removeItem(RUNNING_KEY);
  } catch {
    /* not kept */
  }
};

function readDraft(): Draft | null {
  try {
    const d = JSON.parse(sessionStorage.getItem(DRAFT_KEY) ?? "null") as (Draft & { market?: MarketCode }) | null;
    if (!d || typeof d.name !== "string" || !Array.isArray(d.parts)) return null;
    // A draft from before #945 has one market.
    const ms = Array.isArray(d.markets) ? d.markets : d.market ? [d.market] : ["us"];
    return {
      name: d.name.slice(0, NAME_MAX),
      markets: ordered(ms.filter((m): m is MarketCode => marketCodes.has(m))),
      // Typed tariff codes are kept too, or a refresh would drop them.
      parts: d.parts.slice(0, PARTS_MAX).map((p) => ({ name: String(p?.name ?? "").slice(0, PART_MAX), country: String(p?.country ?? "").slice(0, PART_MAX), ...(typeof p?.hs === "string" && p.hs ? { hs: p.hs.slice(0, 16) } : {}) })),
      assembly: typeof d.assembly === "string" ? d.assembly.slice(0, PART_MAX) : "",
      productHs: typeof d.productHs === "string" ? d.productHs.slice(0, 16) : "",
      family: families.some((f) => f.id === d.family) ? d.family : "",
      bom: d.bom && Array.isArray(d.bom.product?.components) && Array.isArray(d.bom.parts) ? d.bom : null,
    };
  } catch {
    return null;
  }
}
// The table a parts list fills in: each component and its country, and
// where it is put together (the plant that runs most of the steps).
function fromImport(r: ImportResponse): { parts: Part[]; assembly: string } {
  const p = r.product;
  const parts = p.components.slice(0, PARTS_MAX).map((c) => ({ name: c.name.slice(0, PART_MAX), country: matchCountry(c.made_in) ?? c.made_in }));
  const count = new Map<string, number>();
  for (const o of p.operations ?? []) if (o.plant) count.set(o.plant, (count.get(o.plant) ?? 0) + 1);
  const top = [...count].sort((a, b) => b[1] - a[1])[0]?.[0];
  const country = p.plants?.find((x) => x.id === top)?.country ?? "";
  return { parts, assembly: matchCountry(country) ?? country };
}
const sameTable = (a: { parts: Part[]; assembly: string }, b: { parts: Part[]; assembly: string }) => {
  const key = (x: { parts: Part[]; assembly: string }) =>
    JSON.stringify([x.parts.filter((p) => p.name.trim()).map((p) => [p.name.trim().toLowerCase(), matchCountry(p.country)]), matchCountry(x.assembly)]);
  return key(a) === key(b);
};

const stepInUrl = (): 1 | 2 => (new URLSearchParams(window.location.search).get("step") === "2" ? 2 : 1);
const stepUrl = (step: 1 | 2) => {
  const q = new URLSearchParams(window.location.search);
  q.delete("only");
  q.delete("fresh");
  q.delete("codes");
  q.delete("step");
  if (step === 2) q.set("step", "2");
  const search = q.toString();
  return `${window.location.pathname}${search ? `?${search}` : ""}${window.location.hash}`;
};

// The draft and the step exist only in the browser, so the form is drawn
// there, starting from them; the server sends the bar and an empty page.
const noSubscribe = () => () => {};
export function BusinessCheck() {
  const params = useSearchParams();
  const task = params.get("task");
  const fresh = params.get("new");
  const inBrowser = useSyncExternalStore(noSubscribe, () => true, () => false);
  // Next keeps this page mounted but hidden after a link away (Activity), so
  // coming back would show the old state: a finished "Checking" screen or
  // the countries of the last check (#1258). Each time the page is shown
  // again, the form starts over from the draft and the URL.
  // React's development double run hides and shows at once, so only a page
  // that was hidden for a moment (a real navigation) starts over.
  // The address is read here, before the old form's effects run again and
  // tidy ?only and ?fresh out of it.
  // On a link inside the app, the first render comes before Next updates
  // the address, so it still reads the page linked from (#1279). The layout
  // effect sees the new address; when it differs, the form starts over.
  const [firstSearch] = useState(() => (typeof window === "undefined" ? null : window.location.search));
  const [visit, setVisit] = useState<{ n: number; search: string | null }>({ n: 0, search: null });
  const hiddenAt = useRef<number | null>(null);
  useLayoutEffect(() => {
    const search = window.location.search;
    if (hiddenAt.current !== null && Date.now() - hiddenAt.current > 50) {
      setVisit((v) => ({ n: v.n + 1, search }));
    } else if (hiddenAt.current === null && firstSearch !== null && search !== firstSearch) {
      setVisit((v) => (v.search === null ? { n: v.n + 1, search } : v));
    }
    hiddenAt.current = null;
    return () => {
      hiddenAt.current = Date.now();
    };
  }, [firstSearch]);
  if (!inBrowser)
    return (
      <div className="biz">
        <BusinessBar />
        <main id="main" className="biz-check" aria-busy="true" />
      </div>
    );
  // A check from the task queue, as it runs (?task=…).
  if (task && getTask(task)) return <CheckWatch key={task} id={task} />;
  // "Run in background" opens a new, empty form (?new=…).
  const draft = fresh ? null : readDraft();
  // From the answers page (#1185): "Check again" (?only=ca) re-checks only
  // the country that did not finish, on step 2 with the same parts; "another
  // country" (?fresh=1) keeps the parts but unticks the countries checked.
  const q = new URLSearchParams(visit.search ?? window.location.search);
  const only = ordered((q.get("only") ?? "").split(",").filter((c): c is MarketCode => marketCodes.has(c)));
  let step: 1 | 2 = q.get("step") === "2" && draft?.name.trim() ? 2 : 1;
  if (draft && only.length) {
    draft.markets = only;
    if (draft.name.trim() && draft.parts.some((p) => p.name.trim())) step = 2;
  } else if (draft && q.get("fresh") === "1") {
    draft.markets = [];
    step = 1;
  }
  // "Add the codes" on the answers page (#1255): step 2 with the tariff code
  // fields of that country, the first empty one focused.
  return <CheckForm key={`${visit.n}-${fresh ?? ""}`} draft={draft} initialStep={step} focusCodes={step === 2 && q.get("codes") === "1"} />;
}

function CheckForm({ draft, initialStep, focusCodes = false }: { draft: Draft | null; initialStep: 1 | 2; focusCodes?: boolean }) {
  const router = useRouter();
  const noCreate = !canCreate(useWorkspaceRole());
  const signedIn = useSignedIn();
  const id = useId();
  // A check sent before a refresh (#1248): wait for its saved answers.
  const [waiting, setWaiting] = useState<Running | null>(() => (draft?.name.trim() ? readRunning() : null));
  const [step, setStep] = useState<1 | 2>(waiting ? 2 : initialStep);
  const [name, setName] = useState(draft?.name ?? "");
  const [markets, setMarkets] = useState<MarketCode[]>(draft?.markets ?? ["us"]);
  const [runs, setRuns] = useState<Run[]>([]);
  const [parts, setParts] = useState<Part[]>(draft?.parts.length ? draft.parts : [blank(), blank(), blank()]);
  const [assembly, setAssembly] = useState(draft?.assembly ?? "");
  const [bom, setBom] = useState<Bom | null>(draft?.bom ?? null);
  // Rules checks outside the U.S. read tariff (HS) codes (#1183): the
  // fields show only when such a country is ticked.
  const [productHs, setProductHs] = useState(draft?.productHs ?? "");
  const [family, setFamily] = useState(draft?.family ?? "");
  const needsCodes = markets.some((m) => m !== "us");
  const fromFile = bom !== null && sameTable(bom, { parts, assembly });
  const planFamily = bom?.family || family;
  const steps = partSteps(planFamily);
  const stepOf = (p: Part) => (p.group !== undefined && steps.some((g) => g.id === p.group) ? p.group : p.group === "" ? "" : partGroup(p.name, planFamily));
  const [busy, setBusy] = useState(false);
  // A parts list file is being read: the form is locked until it is in (4 Dec).
  const [reading, setReading] = useState(false);
  const [stages, setStages] = useState<PredictStage[]>([]);
  // Set before the request starts, so clicks in the same moment can't send
  // a second check before the button re-renders as disabled (#936).
  const sending = useRef(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [errors, setErrors] = useState<Errors>({});
  const [pasteNote, setPasteNote] = useState<string | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const moved = useRef(false);
  // Sent to the background, or left: the task queue opens the answer.
  const backgrounded = useRef(false);
  const shown = useRef(false);
  useEffect(() => {
    shown.current = true;
    return () => {
      shown.current = false;
    };
  }, []);
  const toBackground = () => {
    backgrounded.current = true;
    router.push(`/business/check?new=${Date.now()}`);
  };

  // Step 2 in the URL without a draft (a shared link, a cleared tab): drop
  // it, so Back doesn't lead to an empty step. Back and Forward then move
  // between the steps.
  useEffect(() => {
    const q = new URLSearchParams(window.location.search);
    if (q.has("only") || q.has("fresh") || q.has("codes") || stepInUrl() !== initialStep) {
      window.history.replaceState(window.history.state, "", stepUrl(initialStep));
    }
    const onPop = () => {
      moved.current = true;
      setProblem(null);
      setErrors({});
      setStep(stepInUrl() === 2 && (readDraft()?.name.trim() ?? "") ? 2 : 1);
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, [initialStep]);

  useEffect(() => {
    try {
      sessionStorage.setItem(DRAFT_KEY, JSON.stringify({ name, markets, parts, assembly, productHs, family, bom } satisfies Draft));
    } catch {
      /* private mode or full: the draft just isn't kept */
    }
  }, [name, markets, parts, assembly, productHs, family, bom]);

  useEffect(() => {
    if (!focusCodes) return;
    const t = setTimeout(() => {
      const fields = [...document.querySelectorAll<HTMLInputElement>(`input[id^="${id}-p"][id$="-hs"]`)];
      (fields.find((f) => !f.value) ?? fields[0])?.focus();
    }, 0);
    return () => clearTimeout(t);
  }, [focusCodes, id]);

  // Focus the new step's heading after the user changes step (#928), not on
  // first load.
  useEffect(() => {
    if (!moved.current) return;
    moved.current = false;
    heading.current?.focus();
  }, [step, busy]);

  // After a refresh during a check: the server keeps running it and saves
  // the answers. Look for them every few seconds and open them when all
  // countries are in, instead of asking for a second check (#1248).
  const routerRef = useRef(router);
  useEffect(() => {
    routerRef.current = router;
  }, [router]);
  useEffect(() => {
    if (!waiting) return;
    let stopped = false;
    const look = async () => {
      if (stopped) return;
      // The check finished in this tab after all (the page was only hidden,
      // not reloaded): that check opens its own answers.
      const late = Date.now() - waiting.startedAt > RUNNING_MS;
      if (!late && !readRunning()) {
        setWaiting(null);
        return;
      }
      let found: string[] = [];
      try {
        const { cases } = await api.listCases();
        found = cases
          .filter((c) => !c.pinned && (c.display_name === waiting.name || c.product_name === waiting.name) && Date.parse(c.updated_at) >= waiting.startedAt - 5000)
          .sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at))
          .slice(0, waiting.count)
          .map((c) => c.id);
      } catch {
        /* try again on the next look */
      }
      if (stopped) return;
      if (found.length >= waiting.count || (late && found.length)) {
        setRunning(null);
        routerRef.current.push(waiting.count === 1 && found.length === 1 ? `/cases/${encodeURIComponent(found[0])}/origin` : `/business/answers?${new URLSearchParams({ ids: found.join(",") })}`);
        return;
      }
      if (late) {
        setRunning(null);
        setWaiting(null);
        setProblem("Your last check did not come back. Your parts are kept. Check again.");
        return;
      }
      timer = setTimeout(look, 5000);
    };
    let timer = setTimeout(look, 0);
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [waiting]);
  const stopWaiting = () => {
    setRunning(null);
    setWaiting(null);
    moved.current = true;
  };

  const goTo = (s: 1 | 2) => {
    moved.current = true;
    setProblem(null);
    setErrors({});
    if (s === 1) window.history.replaceState(window.history.state, "", stepUrl(1));
    else if (stepInUrl() !== 2) window.history.pushState(window.history.state, "", stepUrl(2));
    setStep(s);
  };

  // A parts list fills in the name (unless one was typed), the parts and the
  // assembly country, then shows them on step 2 to check.
  // A file over parts typed by hand asks first (#1268): typed rows are
  // never replaced unseen. Parts from an earlier, unchanged file are replaced.
  const [dropAgain, setDropAgain] = useState(false);
  const [pending, setPending] = useState<{ r: ImportResponse; file: string; count: number } | null>(null);
  const typedRows = parts.filter((p) => p.name.trim()).length;
  const imported = (r: ImportResponse, file: string) => {
    if (typedRows > 0 && !(bom && sameTable(bom, { parts, assembly }))) {
      setPending({ r, file, count: Math.min(r.product.components.length, PARTS_MAX) });
      if (name.trim()) goTo(2);
      return;
    }
    fill(r, file);
  };
  // The name a file gives: its product name, else one from the file name.
  const fileGivenName = (productName: string, file: string) => {
    const importedName = productName.trim();
    return (importedName && !/^your product$/i.test(importedName) ? importedName : nameFromFile(file)).slice(0, NAME_MAX);
  };
  // A name the last file filled in is not a typed one (#1352): the next file,
  // or "Use another file", replaces it. Only a name the user typed stays.
  const typedName = () => {
    const n = name.trim();
    return n && !(bom && n === fileGivenName(bom.product.name, bom.file).trim()) ? n : "";
  };
  const fill = (r: ImportResponse, file: string) => {
    setPending(null);
    const t = fromImport(r);
    const n = typedName() || fileGivenName(r.product.name, file);
    setName(n);
    setParts(t.parts.length ? t.parts : [blank()]);
    setAssembly(t.assembly);
    setBom({ source_id: r.source_id, expires_at: r.expires_at, file, product: r.product, family: r.family, familyGuessed: r.family_source === "ai" && !!r.family, economics: r.economics, ...t });
    setProblem(null);
    setDropAgain(false);
    if (n.trim()) {
      setErrors({});
      return;
    }
    // The file gave no product name (#1179): say the list was read and ask
    // for the name, instead of staying on step 1 with no sign of it.
    const count = t.parts.length;
    goTo(1);
    setErrors({ [`${id}-name`]: `Your parts list is read: ${count} part${count === 1 ? "" : "s"}. Add the product name to continue.` });
    setTimeout(() => focusField(`${id}-name`), 0);
  };

  const clearFile = () => {
    setName(typedName());
    setBom(null);
    setParts([blank()]);
    setAssembly("");
    setProductHs("");
    setDropAgain(false);
  };

  const focusField = (fid: string) => {
    const el = document.getElementById(fid);
    el?.focus();
    el?.scrollIntoView?.({ block: "center" });
  };

  const next = (e: FormEvent) => {
    e.preventDefault();
    const errs: Errors = {};
    if (!name.trim()) errs[`${id}-name`] = "Add the product name.";
    if (markets.length === 0) errs[`${id}-markets`] = "Tick at least one country.";
    setErrors(errs);
    const first = Object.keys(errs)[0];
    if (first) {
      focusField(first === `${id}-markets` ? `${id}-m-us` : first);
      return;
    }
    goTo(2);
    if (bom && Object.keys(validate()).length === 0) void check(e);
  };

  // Every problem on step 2, keyed by field id, in page order.
  const validate = (): Errors => {
    const errs: Errors = {};
    const filled = parts.map((p, i) => ({ p, i })).filter(({ p }) => p.name.trim() || p.country.trim());
    if (filled.length === 0) errs[`${id}-p0-name`] = "Add at least one part and the country that makes it.";
    const seen = new Map<string, number>();
    for (const { p, i } of filled) {
      const key = p.name.trim().toLowerCase();
      if (!key) errs[`${id}-p${i}-name`] = "Name this part, or clear the row.";
      else if ((key.match(/\p{L}/gu) ?? []).length < 2) errs[`${id}-p${i}-name`] = "Name this part in words, for example Motor.";
      else if (seen.has(key)) errs[`${id}-p${i}-name`] = `This part is already on row ${seen.get(key)! + 1}.`;
      else seen.set(key, i);
      if (!p.country.trim()) errs[`${id}-p${i}-country`] = "Add the country that makes this part.";
      else if (!matchCountry(p.country)) errs[`${id}-p${i}-country`] = notListed(p.country);
      if (needsCodes && !hsOk(p.hs)) errs[`${id}-p${i}-hs`] = hsProblem(p.hs, "8501.10");
    }
    if (!assembly.trim()) errs[`${id}-assembly`] = "Add the country where the product is put together.";
    else if (severalCountries(assembly)) errs[`${id}-assembly`] = "Pick one country: where the final assembly happens.";
    else if (!matchCountry(assembly)) errs[`${id}-assembly`] = notListed(assembly);
    if (needsCodes && !hsOk(productHs)) errs[`${id}-product-hs`] = hsProblem(productHs, "8419.89");
    return errs;
  };

  const check = async (e: FormEvent) => {
    e.preventDefault();
    if (sending.current) return;
    const errs = validate();
    setErrors(errs);
    const first = Object.keys(errs)[0];
    if (first) {
      const n = Object.keys(errs).length;
      setProblem(n === 1 ? "One thing to fix before the check." : `${n} things to fix before the check.`);
      focusField(first);
      return;
    }
    if (noCreate) {
      setProblem("Your workspace role can view products but not check new ones.");
      return;
    }
    sending.current = true;
    setProblem(null);
    setStages([]);
    startRunning(name.trim(), ordered(markets).length);
    moved.current = true;
    backgrounded.current = false;
    setBusy(true);
    let task = "";
    const sent = parts.filter((p) => p.name.trim()).map((p) => ({ name: p.name.trim(), country: matchCountry(p.country) ?? p.country }));
    // The steps and countries as they come in: on this screen and on the task.
    const onStage = (st: PredictStage) => {
      const merge = (xs: PredictStage[]) => (xs.some((x) => x.name === st.name) ? xs.map((x) => (x.name === st.name ? st : x)) : [...xs, st]);
      setStages(merge);
      if (task) updateTask(task, { stages: merge(getTask(task)?.stages ?? []) });
    };
    const showRuns = (rs: Run[]) => {
      setRuns(rs);
      if (task) updateTask(task, { runs: rs });
    };
    const run = async (): Promise<string> => {
      // Lets startTask name the task before the first step comes in.
      await Promise.resolve();
      // The assembly country becomes one plant with one final assembly step,
      // so the engine reads it as a structured fact, as from the full form.
      // An unchanged parts list goes as the file gave it, with its money, as
      // from the full form. An edited one goes as the table, still with the
      // file's family and tariff code (as the full form keeps them after edits).
      const components: Component[] = parts
        .filter((p) => p.name.trim())
        .map((p) => {
          const group = stepOf(p);
          return { name: p.name.trim(), made_in: matchCountry(p.country)!, ...(group ? { group } : {}), ...(needsCodes && p.hs?.trim() ? { hts: hsClean(p.hs) } : {}) };
        });
      // Codes typed here go on the file's own parts too, matched by name.
      const typedHs = new Map(needsCodes ? parts.filter((p) => p.hs?.trim()).map((p) => [p.name.trim().toLowerCase(), hsClean(p.hs)]) : []);
      let product = fromFile
        ? { ...bom.product, name: name.trim(), ...(!bom.family && family ? { family } : {}), components: bom.product.components.map((c) => {
            const group = c.group || partGroup(c.name, planFamily);
            return { ...c, ...(group ? { group } : {}), ...(typedHs.has(c.name.trim().toLowerCase()) ? { hts: typedHs.get(c.name.trim().toLowerCase()) } : {}) };
          }) }
        : {
            name: name.trim(),
            family: bom?.family || family || undefined,
            plants: [{ id: "p1", name: "", country: matchCountry(assembly)! }],
            components,
            operations: [{ name: "Final assembly", plant: "p1" }],
          };
      // Countries other than the U.S. check the written rules, which need a
      // tariff code for the product and every part. Codes left blank are filled
      // with the top suggestion before the check, so these countries get an
      // answer instead of "Needs the tariff codes" (#1335). Typed codes win.
      let goodHts = (needsCodes && hsClean(productHs)) || bom?.product.hts || "";
      let suggested = 0;
      if (needsCodes) {
        const filled = await fillMissingCodes(product, goodHts);
        product = filled.product;
        goodHts = filled.goodHts;
        suggested = filled.count;
      }
      const base = predictBody({ date: today(), tab: "parts", name, hts: goodHts, family: bom?.family || family, facts: "", product, extra: {} });
      // Keep one slot free under the four-request per-user limit.
      // The steps shown are the first country's.
      const order = ordered(markets);
      let current: Run[] = order.map((code) => ({ code, state: "checking" }));
      showRuns(current);
      const mark = (code: MarketCode, state: Run["state"]) => {
        current = current.map((r) => (r.code === code ? { ...r, state } : r));
        showRuns(current);
      };
      const results: PromiseSettledResult<Awaited<ReturnType<typeof streamPredict>>>[] = [];
      let next = 0;
      const runCountry = (code: MarketCode, i: number) => {
          const body: PredictRequest = { ...base, source_id: fromFile ? bom.source_id : undefined, source_expires_at: fromFile ? bom.expires_at : undefined, economics: fromFile && code === "us" ? bom.economics : undefined, jurisdiction: code };
          return streamPredict(body, i === 0 ? onStage : () => {}).then(
            (c) => {
              mark(code, "done");
              return c;
            },
            (e) => {
              mark(code, "failed");
              throw e;
            },
          );
      };
      await Promise.all(Array.from({ length: Math.min(3, order.length) }, async () => {
        while (next < order.length) {
          const i = next++;
          try {
            results[i] = { status: "fulfilled", value: await runCountry(order[i], i) };
          } catch (reason) {
            results[i] = { status: "rejected", reason };
          }
        }
      }));
      setRunning(null);
      const ok = results.flatMap((r, i) => (r.status === "fulfilled" && r.value.id ? [{ code: order[i], id: r.value.id }] : []));
      // The answers page shows these at once, then reads the saved cases (#1182).
      for (const r of results) if (r.status === "fulfilled" && r.value.id) put(`case:${r.value.id}`, r.value);
      if (ok.length === 0) {
        const err = results.find((r) => r.status === "rejected")?.reason;
        throw new Error(
          isSigninRequired(err)
            ? "Sign in with Google to check a product. The button is at the top right."
            : err instanceof ApiError && (err.code === "privacy_blocked" || err.code === "source_expired" || (err.status === 400 && err.code === "invalid_input"))
              ? err.message
              : unavailableMessage(err) ?? "The check did not finish. Nothing is lost. Try again in a moment.",
        );
      }
      // One country or several: the plain answers page, one row per country,
      // so a business visitor stays in the business view (#932). The draft
      // stays, so "Check the same parts for another country" starts from it.
      const failed = order.filter((c) => !ok.some((x) => x.code === c));
      const q = new URLSearchParams({ ids: ok.map((x) => x.id).join(",") });
      if (failed.length) q.set("failed", failed.join(","));
      // Why each one did not finish, so the answers page can say so (#1268):
      // too many checks at once (429), or the connection dropped.
      const why = (code: MarketCode) => {
        const e = results[order.indexOf(code)];
        const err = e?.status === "rejected" ? e.reason : null;
        return err instanceof ApiError ? (err.status === 429 ? "busy" : err.code === "network" ? "network" : "") : "";
      };
      const busyCodes = failed.filter((c) => why(c) === "busy");
      const droppedCodes = failed.filter((c) => why(c) === "network");
      if (busyCodes.length) q.set("busy", busyCodes.join(","));
      if (droppedCodes.length) q.set("dropped", droppedCodes.join(","));
      if (suggested) q.set("codes", "suggested");
      // One country, all done: straight to its answer, where the changes
      // that could lower the tax sit under the likely origin (4 Dec). Several
      // countries keep the answers page, one row each.
      if (order.length === 1 && ok.length === 1) return `/cases/${encodeURIComponent(ok[0].id)}/origin`;
      return `/business/answers?${q}`;
    };
    const work = run();
    task = startTask({ kind: "check", label: name.trim() || "New check", live: (tid) => `/business/check?task=${tid}`, retry: run }, work);
    updateTask(task, { sent });
    try {
      const href = await work;
      // Sent to the background, or left: the task queue opens the answer.
      if (backgrounded.current || !shown.current) return;
      router.push(href);
    } catch (err) {
      if (backgrounded.current || !shown.current) return;
      sending.current = false;
      moved.current = true;
      setBusy(false);
      setProblem(err instanceof Error ? err.message : String(err));
    }
  };

  // Any edit clears that field's message and the summary, so neither names a
  // gap already fixed.
  const clear = (fid: string) => {
    setProblem(null);
    setErrors((x) => {
      if (!(fid in x)) return x;
      const rest = { ...x };
      delete rest[fid];
      return rest;
    });
  };
  const setPart = (i: number, k: keyof Part, v: string) => {
    setPasteNote(null);
    clear(`${id}-p${i}-${k}`);
    setParts((xs) => xs.map((p, j) => (j === i ? { ...p, [k]: v } : p)));
  };
  const addPart = (focus: boolean) => {
    if (parts.length >= PARTS_MAX) return;
    const i = parts.length;
    setParts((xs) => [...xs, blank()]);
    if (focus) setTimeout(() => document.getElementById(`${id}-p${i}-name`)?.focus(), 0);
  };
  // Keep the selection and existing rows when filling a pasted column (#1205).
  const pasteRows = (i: number, field: PasteField, e: ClipboardEvent<HTMLInputElement>) => {
    const r = pasteIntoParts(parts, i, field, e.clipboardData.getData("text"), [e.currentTarget.selectionStart ?? 0, e.currentTarget.selectionEnd ?? 0], { max: PARTS_MAX, nameMax: PART_MAX, hs: needsCodes });
    if (!r) return;
    e.preventDefault();
    setPasteNote(r.note);
    if (!r.changed) return;
    setParts(r.parts);
    setErrors({});
    setProblem(null);
    setTimeout(() => document.getElementById(`${id}-p${r.focus.row}-${r.focus.field}`)?.focus(), 0);
  };
  const removePart = (i: number) => {
    setPasteNote(null);
    setErrors({});
    setProblem(null);
    // The last row is cleared, not removed, so the table keeps one row (#1268).
    setParts((xs) => (xs.length === 1 ? [blank()] : xs.filter((_, j) => j !== i)));
  };

  // Enter in the parts table moves to the next field, and on the last row
  // adds a row, instead of running the check (#934).
  const onTableKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
    e.preventDefault();
    const inputs = [...(e.currentTarget.closest("tbody")?.querySelectorAll<HTMLInputElement>("input") ?? [])];
    const at = inputs.indexOf(e.currentTarget);
    if (at < inputs.length - 1) inputs[at + 1].focus();
    else if (parts.length < PARTS_MAX) addPart(true);
    else document.getElementById(`${id}-assembly`)?.focus();
  };

  const err = (fid: string) => errors[fid];
  const described = (fid: string) => (errors[fid] ? `${fid}-err` : undefined);
  // A close typo's message offers the country it likely means (#1204).
  const applySuggestion = (fid: string, country: string) => {
    if (fid === `${id}-assembly`) {
      setAssembly(country);
      clear(fid);
    } else {
      const i = Number(fid.slice(`${id}-p`.length).split("-")[0]);
      setPart(i, "country", country);
    }
    document.getElementById(fid)?.focus();
  };
  // What a typed country was matched to, when it reads differently
  // ("Korea" → South Korea, "CN" → China), so nothing changes unseen (#1249).
  const matchHint = (fid: string, typed: string) => {
    const m = errors[fid] ? null : matchedAs(typed);
    return m ? <span className="biz-help biz-matched">Read as {m}</span> : null;
  };
  const fieldError = (fid: string) => {
    const msg = errors[fid];
    if (!msg) return null;
    const meant = /Did you mean (.+)\?$/.exec(msg)?.[1];
    return (
      <span id={`${fid}-err`} className="biz-field-error" aria-live="polite">
        {msg}
        {meant && (
          <>
            {" "}
            <button type="button" className="biz-link biz-suggest" onClick={() => applySuggestion(fid, meant)}>
              Use {meant}
            </button>
          </>
        )}
      </span>
    );
  };

  return (
    <div className="biz">
      <BusinessBar />
      <main id="main" className="biz-check">
        <datalist id={`${id}-countries`}>
          {allCountries.map(([n]) => (
            <option key={n} value={n} />
          ))}
        </datalist>

        {step === 1 ? (
          <div className="biz-check-row">
          <div className="biz-check-col">
            <div className="biz-check-head">
              <p className="biz-eyebrow">
                <span className="mono">1 of 2</span>Your product
              </p>
              <h1 ref={heading} tabIndex={-1}>Check your product</h1>
              <p className="biz-sub">Two short steps. Then you see the likely country.</p>
              {signedIn === false && (
                <p className="biz-filled">Sign in with Google to run the check. The button is at the top right. You can fill this in first: it is kept.</p>
              )}
            </div>
            <form className="biz-form" onSubmit={next} noValidate inert={reading} aria-busy={reading}>
              <div className="biz-field">
                <label htmlFor={`${id}-name`}>What is the product?</label>
                <input
                  id={`${id}-name`}
                  type="text"
                  value={name}
                  maxLength={NAME_MAX}
                  aria-invalid={err(`${id}-name`) ? true : undefined}
                  aria-describedby={described(`${id}-name`) ?? `${id}-name-help`}
                  onChange={(e) => {
                    setName(e.target.value);
                    clear(`${id}-name`);
                  }}
                  placeholder="For example: Heat gun, 12.5 A"
                  autoComplete="off"
                />
                {fieldError(`${id}-name`)}
                <span id={`${id}-name-help`} className="biz-help">A short name is enough.</span>
              </div>
              {!bom?.family && (
                <div className="biz-field">
                  <label htmlFor={`${id}-family`}>Product type <span className="biz-help">(optional)</span></label>
                  <select id={`${id}-family`} className="min-h-12 w-full rounded-lg border border-line bg-sheet px-3.5 text-base text-ink" value={family} onChange={(e) => setFamily(e.target.value)}>
                    <option value="">Not selected</option>
                    {families.map((f) => <option key={f.id} value={f.id}>{f.name}</option>)}
                  </select>
                </div>
              )}
              <fieldset className="biz-markets" aria-invalid={err(`${id}-markets`) ? true : undefined} aria-describedby={described(`${id}-markets`) ?? `${id}-markets-help`}>
                <legend>Which countries will it be imported into?</legend>
                <p id={`${id}-markets-help`} className="biz-help">
                  Tick all that apply. Each country gets its own answer. That country’s rules decide the import tax, not where it is made.
                </p>
                {fieldError(`${id}-markets`)}
                <div className="biz-regions">
                  {regions.map((r) => (
                    <div key={r.name} className="biz-region" role="group" aria-labelledby={`${id}-r-${r.name}`}>
                      <h3 id={`${id}-r-${r.name}`}>{r.name}</h3>
                      {r.items.map((m) => (
                        <label key={m.code} className="biz-market">
                          <input
                            id={`${id}-m-${m.code}`}
                            type="checkbox"
                            checked={markets.includes(m.code)}
                            onChange={() => {
                              clear(`${id}-markets`);
                              setMarkets((xs) => (xs.includes(m.code) ? xs.filter((x) => x !== m.code) : ordered([...xs, m.code])));
                            }}
                          />
                          <span>
                            <b>{m.name}</b>
                            <span>{m.what}</span>
                          </span>
                        </label>
                      ))}
                      {r.name === "Asia and Pacific" && (
                        <p className="biz-help">
                          Japan needs a trade agreement and a tariff code, so it uses the{" "}
                          <Link href="/cases/new?via=business" className="biz-link">full form</Link>.
                        </p>
                      )}
                    </div>
                  ))}
                </div>
                <details className="biz-soon">
                  <summary>Other countries: coming soon</summary>
                  <p>
                    The United States check uses past decisions by U.S. Customs (CBP) on similar products. The other countries here are
                    checked against their own written origin rules, which use the tariff (HS) codes of the product and its parts. You can add the
                    codes on the next step. Countries not listed, such
                    as China, India or Vietnam, are not checked yet.
                  </p>
                </details>
              </fieldset>
              <div className="biz-form-actions">
                <button type="submit" className="biz-btn accent">{bom ? "Check my product" : "Next: your parts"}</button>
                <span className="biz-help" aria-live="polite">
                  {markets.length > 1 ? `${markets.length} countries: ${markets.length} answers, run together` : ""}
                </span>
                <Link href="/cases/new?via=business" className="biz-link biz-push">Use the full form instead</Link>
              </div>
            </form>
          </div>
          <div className="biz-side">
            {bom && !dropAgain ? (
              <FileSummary bom={bom} name={name} onParts={() => goTo(2)} onAnother={clearFile} />
            ) : (
              <BomDrop id={`${id}-bom`} name={name} onImported={imported} onBusy={setReading} />
            )}
          </div>
          </div>
        ) : (
          <div className="biz-check-row">
            <div className="biz-check-col">
              <div className="biz-check-head">
                <p className="biz-eyebrow biz-eyebrow-name">
                  <span className="mono">2 of 2</span>Your parts · {name.trim()}
                </p>
                <h1 ref={heading} tabIndex={-1}>{waiting ? "Your last check is still running" : busy ? "Checking your product" : "List the main parts"}</h1>
                <p className="biz-sub">
                  {waiting
                    ? "The page was reloaded during the check. The check goes on, and its answer opens here when it is saved."
                    : busy
                      ? "This usually takes about a minute. Your parts are kept if you go back."
                      : "For each part, say which country makes it. Start with the biggest parts."}
                </p>
              </div>
              {waiting ? (
                <StillRunning since={waiting.startedAt} onStop={stopWaiting} />
              ) : busy ? (
                <>
                  <CheckProgress stages={stages} parts={parts.filter((p) => p.name.trim())} runs={runs} />
                  <ToBackground onClick={toBackground} />
                </>
              ) : (
                <form className="biz-form" onSubmit={check} noValidate aria-busy={busy || reading} inert={reading}>
                  {pending && (
                    <div role="alertdialog" aria-labelledby={`${id}-replace`} className="biz-filled biz-replace">
                      <p id={`${id}-replace`}>
                        Replace your {typedRows} part{typedRows === 1 ? "" : "s"} with the {pending.count} from {pending.file}? The country where it is put together changes too.
                      </p>
                      <span className="biz-replace-acts">
                        <button type="button" className="biz-btn soft" onClick={() => fill(pending.r, pending.file)}>
                          Replace
                        </button>
                        <button type="button" className="biz-link plain" onClick={() => setPending(null)}>
                          Keep mine
                        </button>
                      </span>
                    </div>
                  )}
                  {bom && (
                    <p role="status" className="biz-filled">
                      {fromFile
                        ? `Filled in from ${bom.file}: ${bom.parts.length} parts. Check them and change anything. The check uses the whole file, with its plants and steps.`
                        : `You changed the list from ${bom.file}, so the check uses this table, not the file.`}
                    </p>
                  )}
                  {bom?.familyGuessed && (
                    <p className="biz-filled">
                      UndeLabs guessed the product type: {familyName(bom.family)}. It is a guess, not from your file. The plan uses it to group the parts. If it is wrong,{" "}
                      <Link href="/cases/new?via=business" className="biz-link">
                        pick the product type in the full form
                      </Link>
                      .
                    </p>
                  )}
                  <table className={needsCodes ? "biz-ptable with-hs" : "biz-ptable"}>
                    <thead>
                      <tr>
                        <th scope="col">Part</th>
                        <th scope="col">Made in</th>
                        {needsCodes && <th scope="col">Tariff code (HS)</th>}
                        <th scope="col"><span className="sr-only">Remove</span></th>
                      </tr>
                    </thead>
                    <tbody>
                      {parts.map((p, i) => {
                        const nf = `${id}-p${i}-name`;
                        const cf = `${id}-p${i}-country`;
                        const hf = `${id}-p${i}-hs`;
                        return (
                          <tr key={i}>
                            <td>
                              <input id={nf} type="text" aria-label={`Part ${i + 1} name`} value={p.name} maxLength={PART_MAX} aria-invalid={err(nf) ? true : undefined} aria-describedby={described(nf)} onChange={(e) => setPart(i, "name", e.target.value)} onPaste={(e) => pasteRows(i, "name", e)} onKeyDown={onTableKey} placeholder={i === 0 ? (needsCodes ? "Motor" : "For example: Motor") : ""} autoComplete="off" />
                              {fieldError(nf)}
                              {steps.length > 0 && !fromFile && p.name.trim() && (
                                <select className="biz-step" aria-label={`Production step of part ${i + 1}`} value={stepOf(p)} onChange={(e) => setPart(i, "group", e.target.value)}>
                                  <option value="">Step: not sure</option>
                                  {steps.map((g) => <option key={g.id} value={g.id}>Step: {g.name}</option>)}
                                </select>
                              )}
                            </td>
                            <td>
                              <input id={cf} type="text" aria-label={`Country that makes part ${i + 1}`} list={`${id}-countries`} value={p.country} maxLength={PART_MAX} aria-invalid={err(cf) ? true : undefined} aria-describedby={described(cf)} onChange={(e) => setPart(i, "country", e.target.value)} onPaste={(e) => pasteRows(i, "country", e)} onKeyDown={onTableKey} placeholder={i === 0 ? (needsCodes ? "China" : "For example: China") : ""} autoComplete="off" />
                              {fieldError(cf)}
                              {matchHint(cf, p.country)}
                            </td>
                            {needsCodes && (
                              <td>
                                <input id={hf} type="text" inputMode="decimal" aria-label={`Tariff code (HS) of part ${i + 1}, optional`} value={p.hs ?? ""} maxLength={16} aria-invalid={err(hf) ? true : undefined} aria-describedby={described(hf) ?? `${id}-hs-help`} onChange={(e) => setPart(i, "hs", e.target.value)} onKeyDown={onTableKey} placeholder={i === 0 ? "8501.10" : ""} autoComplete="off" />
                                {fieldError(hf)}
                              </td>
                            )}
                            <td>
                              <button type="button" className="biz-icon-btn" aria-label={parts.length === 1 ? `Clear part ${i + 1}` : `Remove part ${i + 1}`} title={parts.length === 1 ? "Clear this part" : "Remove this part"} disabled={parts.length === 1 && !p.name && !p.country && !p.hs} onClick={() => removePart(i)}>
                                <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" aria-hidden="true">
                                  <path d="M18 6 6 18" />
                                  <path d="m6 6 12 12" />
                                </svg>
                              </button>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                  {pasteNote && <p role="status" className="biz-help">{pasteNote}</p>}
                  <div className="biz-tools">
                    {parts.length < PARTS_MAX ? (
                      <button type="button" className="biz-btn soft" onClick={() => addPart(true)}>+ Add a part</button>
                    ) : (
                      <span className="biz-help">{PARTS_MAX} parts is the most here. For a longer list, use the full form.</span>
                    )}
                    <button type="button" className="biz-link plain" onClick={() => document.getElementById(`${id}-bom`)?.scrollIntoView?.({ block: "center" })}>
                      Or use a parts list file
                    </button>
                  </div>
                  <div className="biz-field">
                    <label htmlFor={`${id}-assembly`}>Where is the product put together?</label>
                    <input
                      id={`${id}-assembly`}
                      type="text"
                      list={`${id}-countries`}
                      value={assembly}
                      maxLength={PART_MAX}
                      aria-invalid={err(`${id}-assembly`) ? true : undefined}
                      aria-describedby={described(`${id}-assembly`)}
                      onChange={(e) => {
                        setAssembly(e.target.value);
                        clear(`${id}-assembly`);
                      }}
                      placeholder="For example: Thailand"
                      autoComplete="off"
                    />
                    {fieldError(`${id}-assembly`)}
                    {matchHint(`${id}-assembly`, assembly)}
                  </div>
                  {needsCodes && (
                    <div className="biz-field">
                      <label htmlFor={`${id}-product-hs`}>Tariff code (HS) of the finished product <span className="biz-optional">optional</span></label>
                      <input
                        id={`${id}-product-hs`}
                        type="text"
                        inputMode="decimal"
                        value={productHs}
                        maxLength={16}
                        aria-invalid={err(`${id}-product-hs`) ? true : undefined}
                        aria-describedby={described(`${id}-product-hs`) ?? `${id}-hs-help`}
                        onChange={(e) => {
                          setProductHs(e.target.value);
                          clear(`${id}-product-hs`);
                        }}
                        placeholder="For example: 8419.89"
                        autoComplete="off"
                      />
                      {fieldError(`${id}-product-hs`)}
                      <p id={`${id}-hs-help`} className="biz-help">
                        {markets.filter((m) => m !== "us").map(marketName).join(", ")} {markets.filter((m) => m !== "us").length > 1 ? "check" : "checks"} origin with tariff (HS) codes. Add the codes of the product and its main parts if you know them. Without them, the answer for {markets.filter((m) => m !== "us").length > 1 ? "these countries" : "this country"} waits for the codes. Your customs broker or supplier can give you the codes.
                      </p>
                    </div>
                  )}
                  {problem && <p role="alert" className="biz-problem">{problem}</p>}
                  <div className="biz-form-actions ruled">
                    <button type="button" className="biz-link plain" onClick={() => goTo(1)} disabled={busy}>Back</button>
                    <button type="submit" className="biz-btn accent biz-push" disabled={busy}>{busy ? "Checking…" : "Check my product"}</button>
                  </div>
                </form>
              )}
            </div>
            <div className="biz-side">
            {!busy && !waiting && <BomDrop id={`${id}-bom`} name={name} onImported={imported} onBusy={setReading} />}
            {busy || waiting ? (
              <aside aria-label="Your answer, loading" aria-busy="true" className="biz-next biz-skel">
                <h2>Your likely answer</h2>
                <span className="sk stamp" />
                <span className="biz-skel-row">
                  <span className="sk" style={{ width: 120, height: 36 }} />
                  <span className="sk" style={{ width: 70, height: 14 }} />
                </span>
                <span className="sk" style={{ width: "100%", height: 12 }} />
                <span className="sk" style={{ width: "86%", height: 12 }} />
                <span className="sk" style={{ width: "60%", height: 12 }} />
              </aside>
            ) : (
              <aside aria-label="What happens next" className="biz-next">
                <h2>What happens next</h2>
                <ol>
                  <li><span className="mono">1</span>{markets.length > 1 ? `You see an answer for each of the ${markets.length} countries. It takes about a minute.` : "You see the likely country. It takes about a minute."}</li>
                  <li><span className="mono">2</span>UndeLabs may ask a few questions about how the parts are made. Answering is optional.</li>
                  <li><span className="mono">3</span>{markets.includes("us") ? "You see which production changes could lower the U.S. tax." : "Plans for production changes are for the United States only for now."}</li>
                </ol>
                <p>An estimate. A customs broker confirms it.</p>
              </aside>
            )}
            </div>
          </div>
        )}
      </main>
    </div>
  );
}

// A check sent before the page was reloaded (#1248): the time since it was
// sent, and a way out that keeps the parts (the old check may still be saved).
function StillRunning({ since, onStop }: { since: number; onStop: () => void }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const secs = Math.max(0, Math.round((now - since) / 1000));
  return (
    <section aria-label="Progress" className="biz-form biz-progress">
      <p role="status">
        Looking for the answer<span className="biz-working" aria-hidden="true">{".".repeat((secs % 3) + 1)}</span>
      </p>
      <p className="biz-progress-foot">
        <span className="mono">{secs} s</span>
        <span>since the check was sent</span>
      </p>
      <div className="biz-form-actions ruled">
        <button type="button" className="biz-link plain" onClick={onStop}>
          Stop waiting and change the parts
        </button>
      </div>
    </section>
  );
}

// The check in progress (#930): the backend's steps as they stream, with
// the seconds so far, and the parts that were sent.
function CheckProgress({ stages, parts, runs, from }: { stages: PredictStage[]; parts: Part[]; runs: Run[]; from?: number }) {
  const [since] = useState(() => from ?? Date.now());
  const [now, setNow] = useState(since);
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const secs = Math.max(0, Math.round((now - since) / 1000));
  // The steps finish in the order listed (#1244): a step shows as done only
  // when every step before it is done, and the first open step is the one
  // under way, so a later step that ends early never shows done above an
  // earlier one still working.
  const open = STAGES.findIndex((x) => stages.find((y) => y.name === x.name)?.status !== "done");
  const firstOpen = open === -1 ? STAGES.length : open;
  const state = (_name: PredictStage["name"], i: number) => (i < firstOpen ? "done" : i === firstOpen ? "now" : "todo");
  return (
    <>
      <section aria-label="Progress" className="biz-form biz-progress">
        <ol role="status" aria-live="polite">
          {STAGES.map((x, i) => {
            const st = state(x.name, i);
            const ms = stages.find((y) => y.name === x.name && y.status === "done")?.ms;
            return (
              <li key={x.name} className={st}>
                <span className="dot" aria-hidden="true">
                  {st === "done" && (
                    <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round">
                      <path d="M20 6 9 17l-5-5" />
                    </svg>
                  )}
                </span>
                <span className="t">
                  {x.text}
                  <span className="sr-only">{st === "done" ? " (done)" : st === "now" ? " (in progress)" : ""}</span>
                </span>
                <span className="mono ms">
                  {st === "now" ? <span className="biz-working" aria-hidden="true">Working{".".repeat(secs % 3 + 1)}</span> : st === "done" && ms !== undefined ? `${(ms / 1000).toFixed(1)} s` : ""}
                </span>
              </li>
            );
          })}
        </ol>
        <p className="biz-progress-foot">
          <span className="mono">{secs} s</span>
          {secs >= 75 && <span>Taking longer than usual. Still working.</span>}
        </p>
      </section>
      {runs.length > 1 && (
        <div className="biz-sent">
          <span>Countries · the steps above are for {marketName(runs[0].code)}</span>
          <ul aria-live="polite">
            {runs.map((r) => (
              <li key={r.code}>
                <span>{marketName(r.code)}</span>
                <span>{r.state === "done" ? "Done" : r.state === "failed" ? "Did not finish" : "Checking…"}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
      {parts.length > 0 && (
        <div className="biz-sent">
          <span>What you sent</span>
          <ul>
            {parts.map((p, i) => (
              <li key={i}>
                <span>{p.name.trim()}</span>
                <span>{matchCountry(p.country) ?? p.country}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </>
  );
}

// Lets the check go on in the task queue while a new one is started.
function ToBackground({ onClick }: { onClick: () => void }) {
  return (
    <div className="biz-form-actions ruled">
      <button type="button" className="biz-btn soft" onClick={onClick}>
        {copy.queue.toBackground}
      </button>
      <span className="biz-help">{copy.queue.toBackgroundHint}</span>
    </div>
  );
}

// A check from the task queue (/business/check?task=…): the same progress
// as step 2, then the answer when it is ready.
function CheckWatch({ id }: { id: string }) {
  const t = useTask(id);
  const router = useRouter();
  const done = t?.state === "done" ? t.href : undefined;
  useEffect(() => {
    if (done) router.replace(done);
  }, [done, router]);
  if (!t) return null;
  const failed = t.state === "failed";
  return (
    <div className="biz">
      <BusinessBar />
      <main id="main" className="biz-check">
        <div className="biz-check-row">
          <div className="biz-check-col">
            <div className="biz-check-head">
              <p className="biz-eyebrow biz-eyebrow-name">
                <span className="mono">2 of 2</span>Your parts · {t.label}
              </p>
              <h1>{failed ? <>The check of &ldquo;{t.label}&rdquo; did not finish</> : "Checking your product"}</h1>
              <p className="biz-sub">{failed ? "Nothing is lost. Try again, or change the parts." : "This usually takes about a minute."}</p>
            </div>
            {failed ? (
              <>
                {t.error && <p role="alert" className="biz-problem">{t.error}</p>}
                <div className="biz-form-actions ruled">
                  <Link href="/business/check" className="biz-link plain">Change the parts</Link>
                  {t.retry && <button type="button" className="biz-btn accent biz-push" onClick={() => retryTask(id)}>{copy.queue.retry}</button>}
                </div>
              </>
            ) : (
              <>
                <CheckProgress key={t.since} from={t.since} stages={t.stages ?? []} parts={(t.sent ?? []).map((p) => ({ name: p.name, country: p.country }))} runs={(t.runs ?? []) as Run[]} />
                <ToBackground onClick={() => router.push(`/business/check?new=${Date.now()}`)} />
              </>
            )}
          </div>
        </div>
      </main>
    </div>
  );
}

// fillMissingCodes asks for tariff codes once, for the parts that have none
// (and for the product when it has none), and puts the top suggestion on
// each (#1335). Nothing changes if the suggestions are off or fail: the
// check then runs as before and says which codes it needs.
async function fillMissingCodes<P extends { name: string; family?: string; description?: string; components: Component[] }>(
  product: P,
  goodHts: string,
): Promise<{ product: P; goodHts: string; count: number }> {
  const missing = product.components.map((c, i) => ({ c, i })).filter(({ c }) => c.name.trim() && !c.hts?.trim()).slice(0, 20);
  if (missing.length === 0 && goodHts) return { product, goodHts, count: 0 };
  try {
    const res = await api.partsHtsSuggest({
      product: {
        name: product.name,
        family: product.family || undefined,
        description: product.description,
        hts: goodHts || undefined,
        plants: [],
        operations: [],
        components: missing.map(({ c }) => ({ name: c.name.trim(), made_in: c.made_in })),
      },
    });
    const parts: PartsSuggestions["parts"] = new Map();
    for (const p of res.parts ?? []) {
      const at = missing[p.index ?? -1];
      if (at) parts.set(at.i, { name: at.c.name.trim(), candidates: p.candidates ?? [] });
    }
    const s: PartsSuggestions = { parts, good: res.good?.candidates ?? null, reasonsDown: !!res.reasons_unavailable, capped: false };
    const { product: next, filled } = acceptAll(product as unknown as Parameters<typeof acceptAll>[0], s);
    const good = goodHts || s.good?.find((x) => !x.check)?.hts || "";
    return { product: { ...product, components: next.components }, goodHts: good, count: filled + (good && !goodHts ? 1 : 0) };
  } catch {
    return { product, goodHts, count: 0 };
  }
}

function FileSummary({ bom, name, onParts, onAnother }: { bom: Bom; name: string; onParts: () => void; onAnother: () => void }) {
  const from = [...new Set(bom.parts.map((p) => p.country.trim()).filter(Boolean))];
  const e = bom.economics;
  const groups = Object.keys(e?.group_costs ?? {}).length;
  const hts = bom.product.hts;
  const rows: [string, string][] = [["Product", name.trim() || bom.product.name]];
  if (bom.family) rows.push(["Type", familyName(bom.family) + (bom.familyGuessed ? " (guessed)" : "")]);
  rows.push(["Parts", `${bom.parts.length}${from.length ? ` from ${from.join(", ")}` : ""}`]);
  if (bom.assembly) rows.push(["Put together in", bom.assembly]);
  if (e?.annual_import_value_usd) rows.push(["Imports a year", `$${Math.round(e.annual_import_value_usd).toLocaleString("en-US")}`]);
  // One file can carry every plant's costs (#1328): say how many plants.
  const plants = new Set(Object.values(e?.group_costs ?? {}).flatMap((m) => Object.keys(m ?? {}))).size;
  if (groups) rows.push(["Group costs", `${groups}${plants > 1 ? ` at ${plants} plants` : ""}`]);
  const rates = Object.entries(e?.duty_rates ?? {});
  if (rates.length) rows.push(["Duty rates", rates.map(([c, r]) => `${c} ${(r * 100).toLocaleString("en-US", { maximumFractionDigits: 2 })}%`).join(", ")]);
  if (hts) rows.push(["Tariff code", hts]);
  return (
    <section className="biz-card biz-file" aria-label="Your parts list">
      <p className="biz-eyebrow">{bom.file}</p>
      <dl>
        {rows.map(([k, v]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
      <div className="biz-form-actions">
        <button type="button" className="biz-btn soft" onClick={onParts}>Check the parts</button>
        <button type="button" className="biz-link plain" onClick={onAnother}>Use another file</button>
      </div>
    </section>
  );
}
