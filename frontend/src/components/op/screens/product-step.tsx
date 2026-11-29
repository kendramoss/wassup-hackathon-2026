"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Fragment, useEffect, useId, useRef, useState, type ReactNode } from "react";
import {
  api,
  streamPredict,
  type Component,
  type Economics,
  type ExtractMediaResponse,
  type ImportResponse,
  type Operation,
  type Plant,
  type PredictRequest,
  type PredictStage,
  type Product,
} from "@/lib/api/client";
import { clonedFamily } from "@/lib/clone-family";
import { copy } from "@/lib/copy";
import { sourceReference, withSourceReference, freshSourceDraft } from "@/lib/privacy-source";
import { japanAgreements, japanTariffEditions, supportedJapanAgreements, validJapanHS } from "@/lib/japan-preference";
import { rememberDemo } from "@/lib/demo-store";
import { predictBody, productSignature, type Carried } from "@/lib/product-facts-reconcile";
import { ActionSlotProvider } from "../action-bar";
import { CaseTabs, Elapsed, ErrorBox, Footer, Main, Next } from "../chrome";
import { MoneyDrawer, hasAnyMoney, hasMoney, moneySummary, productGroups } from "../money-drawer";
import { opsErrorText } from "../operational-fields";
import { MarketPicker } from "../market-picker";
import type { MarketCode } from "@/lib/market";
import { Combobox, countryOptions, type ComboOption } from "../combobox";
import { HtsField } from "../hts-field";
import { PartSuggestionRow, PartsHtsBar, suggestionFor, withSuggested, type PartsSuggestions } from "../parts-hts";
import { PrefillNote, mergeDutyPrefill, prefillMoney, type Filled } from "../money-prefill";
import { groupName } from "../plan-bits";
import { PdfTableError, pdfToBomCsv } from "@/lib/pdf-bom";
import { isImage, mediaBanner, routeFor, scaledSize, tooLarge } from "@/lib/media-upload";
import { Button, Chip, Country, Panel, PanelHead, Spinner, cx } from "../ui";
import { VIEWER_REASON, canCreate } from "@/lib/roles";
import { useWorkspaceRole } from "@/lib/use-role";
import { familyName, families, groupSuggestions } from "@/lib/families";

type Tab = "parts" | "paste" | "bom";
// Import BOM first: most users have one (18 Oct).
const tabOrder: Tab[] = ["bom", "parts", "paste"];
// Plain tab names for visitors from the business view (?via=business).
const businessTabs: Record<Tab, string> = { bom: "Upload a parts list", parts: "Type the parts", paste: "Paste a description" };

// The plain intro that replaces the heading for business visitors (canvas
// mock "Check a product", option B).
function BusinessIntro() {
  return (
    <section aria-labelledby="biz-intro-title" style={{ fontFamily: "var(--font-instrument), system-ui, sans-serif" }} className="flex flex-wrap items-start gap-6 rounded-2xl bg-sheet p-6 shadow-[0_8px_24px_rgba(19,33,58,0.06),inset_0_0_0_1px_rgba(19,33,58,0.08)]">
      <div className="flex min-w-[260px] flex-1 flex-col gap-2">
        <h1 id="biz-intro-title" className="text-[28px] font-medium tracking-[-0.02em]">Check your product</h1>
        <p className="text-[15px] leading-[22px] text-dim">
          You only need two things: a product name and a list of the main parts with the country that makes each one. Everything else is optional.
        </p>
      </div>
      <ol className="flex flex-wrap gap-3">
        {["Name the product and pick the country you import into", "List the parts, or upload a parts list", "Press the blue button at the end"].map((t, i) => (
          <li key={t} className="flex w-[150px] flex-col gap-1.5 rounded-[10px] bg-paper p-3.5 text-[14px] leading-[19px]">
            <span className="font-mono text-ok">{i + 1}</span>
            {t}
          </li>
        ))}
      </ol>
    </section>
  );
}

// A product name from a BOM's file name, for the name field the moment a
// file is picked: "FL-50 LED Floodlight - BOM Rev A.csv" -> "FL-50 LED
// Floodlight". Generic names ("export (3)", "Book1") give "".
export function nameFromFile(file: string): string {
  const n = file
    .replace(/\.[^.]+$/, "")
    .replace(/[_]+/g, " ")
    .replace(/\b(bill of materials|bom|rev(ision)?\.?\s*[a-z0-9]+|draft|final|copy|v\d+(\.\d+)*|\d{4}[-.]\d{2}([-.]\d{2})?)\b/gi, " ")
    .replace(/\([^)]*\)/g, " ")
    .replace(/\s*[-–—]\s*(?=[-–—]|$)/g, " ")
    .replace(/^\s*[-–—]\s*|\s*[-–—]\s*$/g, "")
    .replace(/\s+/g, " ")
    .trim()
    .replace(/[-–—\s]+$/, "");
  if ((n.match(/[a-z]/gi) ?? []).length < 3 || /^(export|data|sheet\d*|book\d*|untitled|new|file|parts|list)$/i.test(n)) return "";
  // "hair-dryer" -> "Hair dryer"; codes like "FL-50" keep their hyphen.
  const words = /\s/.test(n) || /\d/.test(n) ? n : n.replace(/-+/g, " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}


const today = () => new Date().toISOString().slice(0, 10);

// No empty rows on arrival: the parts tab starts with "+ Add" prompts.
const emptyProduct = (): Product => ({ name: "", plants: [], components: [], operations: [] });

const familyOptions: ComboOption[] = [...families.map((f) => ({ value: f.id, label: f.name })), { value: "", label: "None of these (likely origin only)" }];

// A family typed that isn't listed is checked by the AI (18 Oct). It can
// only answer with a family that exists, or none.
type FamilyCheck =
  | { state: "busy"; typed: string }
  | { state: "match"; typed: string; family: string; confidence: number; reason: string; applied: boolean }
  | { state: "none"; typed: string; reason: string }
  | { state: "unclear"; typed: string; family?: string; reason?: string }
  | { state: "error"; typed: string; message: string };

function FamilyNote({ check, onUse }: { check: FamilyCheck; onUse: (family: string) => void }) {
  const box = "mt-2 border px-3 py-2 text-[12px] leading-relaxed";
  if (check.state === "busy")
    return (
      <p role="status" className={cx(box, "border-line bg-sheet text-dim")}>
        Checking &ldquo;{check.typed}&rdquo; against the supported families…
      </p>
    );
  if (check.state === "error")
    return (
      <p role="alert" className={cx(box, "border-line bg-sheet text-dim")}>
        {check.message}
      </p>
    );
  if (check.state === "unclear")
    return (
      <div role="status" className={cx(box, "border-ask-line bg-ask-wash text-body")}>
        <b className="font-medium text-ask">&ldquo;{check.typed}&rdquo; doesn&apos;t name a product type.</b>{" "}
        {check.family ? (
          <>
            From your parts it looks like {familyName(check.family)}.{" "}
            <button type="button" onClick={() => onUse(check.family!)} className="min-h-7 text-ok underline underline-offset-2">
              Use this family
            </button>
          </>
        ) : (
          <>Type what the product is, e.g. &ldquo;hair dryer&rdquo; or &ldquo;LED floodlight&rdquo;, or pick from the list.</>
        )}
      </div>
    );
  if (check.state === "none")
    return (
      <div role="status" className={cx(box, "border-ask-line bg-ask-wash text-body")}>
        <b className="font-medium text-ask">&ldquo;{check.typed}&rdquo; isn&apos;t a supported family yet.</b> {check.reason} The likely origin still works; the plan search
        needs one of the {families.length} families in the list.
      </div>
    );
  return (
    <div role="status" className={cx(box, "border-ok bg-ok-wash text-body")}>
      <b className="font-medium text-ink">
        &ldquo;{check.typed}&rdquo; {check.applied ? "matched" : "may fit"} {familyName(check.family)}
      </b>{" "}
      <span className="text-dim">({Math.round(check.confidence * 100)}% sure)</span>. {check.reason}
      {!check.applied && (
        <button type="button" onClick={() => onUse(check.family)} className="ml-1 min-h-7 text-ok underline underline-offset-2">
          Use this family
        </button>
      )}
    </div>
  );
}

type Tier = { key: "origin" | "plan" | "money"; label: string; state: "done" | "limited" | "missing"; note: string };

// The first thing the user may have forgotten, and the field to take them
// to (18 Oct). The backend also rejects a plant without a country and a part
// without a name, so these are caught here instead.
export type Gap = { field: string; message: string };
export function findGap(tab: Tab, name: string, date: string, facts: string, product: Product, imported: boolean, failed = false): Gap | null {
  if (name.trim() === "") return { field: "[data-field=name]", message: "Add a product name" };
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) return { field: "[data-field=date]", message: "Add the case date" };
  if (tab === "paste") return facts.trim().length <= 20 ? { field: "#step1-panel textarea", message: "Paste a description (a sentence or more)" } : null;
  if (tab === "bom" && !imported && product.components.length === 0)
    return {
      field: "#step1-panel input[type=file]",
      message: failed ? "Your last file didn't import: fix the rows listed below it, or upload another file" : "Upload a bill of materials",
    };
  for (const [i, pl] of (product.plants ?? []).entries()) {
    if (!pl.name?.trim() && !pl.country.trim()) return { field: `#field-plant-name-${i}`, message: "Fill in or remove this empty plant" };
    if (!pl.country.trim()) return { field: `#field-plant-country-${i}`, message: `Add the country of ${pl.name || "this plant"}` };
  }
  if (product.components.length === 0) return { field: "#field-add-part", message: "Add a part and where it's made" };
  for (const [i, c] of product.components.entries()) {
    if (!c.name.trim()) return { field: `#field-part-name-${i}`, message: c.made_in.trim() ? "Name this part" : "Fill in or remove this empty part" };
    if (!c.made_in.trim()) return { field: `#field-part-country-${i}`, message: `Add the country ${c.name} is made in` };
  }
  // The backend requires every processing step to be named and to run at a
  // plant in the list. Removing a plant leaves its steps unassigned, so this
  // is where the user is sent to choose another.
  const plantIds = new Set((product.plants ?? []).map((p) => p.id));
  for (const [i, o] of (product.operations ?? []).entries()) {
    if (!o.name.trim()) return { field: `#field-op-name-${i}`, message: "Name this processing step or remove it" };
    if (!plantIds.has(o.plant)) return { field: `#field-op-plant-${i}`, message: `Choose the plant that does ${o.name.trim()}` };
  }
  return null;
}

// Scrolls the forgotten field to the middle of the screen, focuses it and
// marks it with a short note until the user types there (or 6 s pass).
function flagField(selector: string, message: string) {
  const el = document.querySelector<HTMLElement>(selector);
  if (!el) return;
  const target = el.classList.contains("sr-only") ? (el.closest("label") ?? el) : el;
  const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
  // Centred both ways, so a field inside the scrolling parts table comes into view too.
  target.scrollIntoView({ behavior: reduce ? "auto" : "smooth", block: "center", inline: "center" });
  el.focus({ preventScroll: true });
  document.querySelectorAll("[data-missing]").forEach((x) => x.removeAttribute("data-missing"));
  document.querySelectorAll(".missing-tip").forEach((x) => x.remove());
  target.setAttribute("data-missing", "");
  const tip = document.createElement("div");
  tip.className = "missing-tip";
  tip.setAttribute("role", "alert");
  tip.textContent = `You may have forgotten this: ${message.charAt(0).toLowerCase()}${message.slice(1)}.`;
  document.body.appendChild(tip);
  const place = () => {
    const r = target.getBoundingClientRect();
    tip.style.left = `${Math.max(8, Math.min(r.left, window.innerWidth - tip.offsetWidth - 8))}px`;
    tip.style.top = `${r.bottom + 8}px`;
  };
  place();
  const done = () => {
    target.removeAttribute("data-missing");
    tip.remove();
    window.removeEventListener("scroll", place, true);
    el.removeEventListener("input", done);
  };
  window.addEventListener("scroll", place, true);
  el.addEventListener("input", done);
  setTimeout(done, 6000);
}

// What each kind of input unlocks (DESIGN.md step 1, the "unlocks" strip).
function unlocks(tab: Tab, facts: string, product: Product, economics: Economics | undefined): Tier[] {
  const plants = product.plants ?? [];
  const parts = product.components.filter((c) => c.name.trim() && c.made_in.trim());
  const countries = new Set(plants.map((p) => p.country.trim()).filter(Boolean));
  // What a plant could take on beyond the groups it makes now.
  const madeAt = (id: string) => new Set([...product.components, ...(product.operations ?? [])].filter((x) => x.plant === id).map((x) => x.group));
  const newGroups = (p: Plant) => (p.capabilities ?? []).filter((g) => g !== "final_assembly" && !madeAt(p.id).has(g));
  const extra = plants.filter((p) => newGroups(p).length > 0);
  const chars = facts.trim().length;
  const origin = tab === "paste" ? chars > 20 : parts.length > 0;
  const plan = tab !== "paste" && countries.size >= 2 && extra.length > 0;
  const money = hasMoney(economics);
  const ops = product.operations?.length ?? 0;
  return [
    {
      key: "origin",
      label: "Likely origin",
      state: origin ? "done" : "missing",
      note: origin
        ? tab === "paste"
          ? `Ready. The analysis reads your ${chars.toLocaleString("en-US")} characters.`
          : `Ready: ${parts.length} component${parts.length === 1 ? "" : "s"}${ops ? `, ${ops} operation${ops === 1 ? "" : "s"}` : ""}.`
        : tab === "paste"
          ? "Needs a description of a sentence or more."
          : "Needs a part and where it's made.",
    },
    {
      key: "plan",
      label: "Plan search",
      state: plan ? "done" : tab !== "paste" && countries.size === 1 ? "limited" : "missing",
      note: plan
        ? `Ready: ${extra.map((p) => `the ${p.name || p.country} could take on ${newGroups(p).length} more group${newGroups(p).length === 1 ? "" : "s"}`).join("; ")}.`
        : tab === "paste"
          ? "Needs plants and parts. Draft them from this text, then check them."
          : countries.size === 1
            ? "Only one country: add a plant in a second country."
            : countries.size < 2
              ? "Needs plants in two countries."
              : "Mark what a plant could also make.",
    },
    {
      key: "money",
      label: "Money per move",
      state: money ? "done" : "missing",
      note: money ? moneySummary(economics) + "." : "Needs imports a year, duty rates and a cost per group.",
    },
  ];
}

export function ProductStep() {
  // A workspace viewer cannot create cases (the server answers 403); say so.
  const noCreate = !canCreate(useWorkspaceRole());
  const router = useRouter();
  const params = useSearchParams();
  const demoId = params.get("demo");
  // ?from=<case>: a pasted case's description, to turn into parts and plants
  // so the plan search can run (#81). The old case stays as it is.
  const fromId = params.get("from");
  // ?via=business: opened from the business view's "full form" links. Same
  // form and checks, with a plain intro, plain tab names and the expert
  // fields folded away (canvas mock "Check a product", option B).
  const viaBusiness = params.get("via") === "business";

  const [tab, setTab] = useState<Tab>(viaBusiness ? "parts" : "bom");
  // The name the import filled in, so a later answer replaces it but never
  // what the user typed.
  const autoName = useRef("");
  // True while the name field holds what an import filled in: it goes with
  // an upload only when the user typed it, so the file can name itself.
  const [nameIsAuto, setNameIsAuto] = useState(false);
  // What the latest import filled in (not the user): a new file replaces
  // exactly these, and a failed file leaves none of the old file behind.
  const autoFamily = useRef(false);
  const autoHts = useRef(false);
  const autoEcon = useRef(false);
  const [importFailed, setImportFailed] = useState(false);
  const [name, setName] = useState("");
  const [date, setDate] = useState(today);
  // The market (D680): sent only once the user picks one, so an untouched
  // picker lets the server read the market from the text.
  const [market, setMarket] = useState<MarketCode>("us");
  const [marketPicked, setMarketPicked] = useState(false);
  const [japanAgreement, setJapanAgreement] = useState("");
  const [japanHts, setJapanHts] = useState("");
  const japan = market === "jp";
  const [family, setFamily] = useState("motorised_tools_small_appliances");
  const [facts, setFacts] = useState("");
  const [hts, setHts] = useState("");
  // Per-part code suggestions (D380), shown under each part until replaced.
  const [partsSugg, setPartsSugg] = useState<PartsSuggestions | null>(null);
  const [product, setProduct] = useState<Product>(emptyProduct);
  const [economics, setEconomics] = useState<Economics | undefined>(undefined);
  // The money as it is now, for an import that finishes after a reset.
  const econRef = useRef<Economics | undefined>(undefined);
  useEffect(() => {
    econRef.current = economics;
  }, [economics]);
  // Names the latest import's duty lookup (#349): a new file, or leaving the
  // page, moves it on, so an older lookup cannot touch money, HTS or the note.
  const lookup = useRef(0);
  useEffect(() => {
    const token = lookup;
    return () => {
      token.current++;
    };
  }, []);
  // Names the latest explicit family choice (#351), separate from the import
  // sequence (#346) and the duty lookup (#349). Every path that sets the family
  // moves it on, so an older AI check or import suggestion cannot apply later.
  const familyReq = useRef(0);
  // The family token as it was when the current upload was picked.
  const familyAtPick = useRef(0);
  useEffect(() => {
    const token = familyReq;
    return () => {
      token.current++;
    };
  }, []);
  const [moneyOpen, setMoneyOpen] = useState(false);
  const [filled, setFilled] = useState<Filled | null>(null);
  const [famCheck, setFamCheck] = useState<FamilyCheck | null>(null);
  // Only a family the user picked goes with an upload; otherwise the file
  // or the AI check chooses it (18 Oct).
  const [familyTouched, setFamilyTouched] = useState(false);
  const [autoFilled, setAutoFilled] = useState<string[] | null>(null);
  const [extra, setExtra] = useState<Carried>({});
  const [sourceRef, setSourceRef] = useState<string | undefined>();
  const [sourceUntil, setSourceUntil] = useState<string | undefined>();
  const [refreshingSource, setRefreshingSource] = useState(false);
  const captureSource = (value: { source_id?: unknown; expires_at?: unknown }) => {
    setSourceRef(sourceReference(value));
    setSourceUntil(typeof value.expires_at === "string" ? value.expires_at : undefined);
  };
  const [demoTitle, setDemoTitle] = useState<string | null>(null);
  const [imported, setImported] = useState<ImportResponse | null>(null);
  const [askName, setAskName] = useState(false);
  const [drafting, setDrafting] = useState<{ since: number } | null>(null);
  const [drafted, setDrafted] = useState<string[] | null>(null);
  // Set when the draft was read from an image or scan (not pasted text).
  const [draftMedia, setDraftMedia] = useState<{ simulated: boolean } | null>(null);
  const [busy, setBusy] = useState(false);
  const [busySince, setBusySince] = useState(0);
  const [stages, setStages] = useState<PredictStage[]>([]);
  const [error, setError] = useState<unknown>(null);
  // "Turn into parts and plants" fails on its own: its retry re-runs the
  // draft, never Find origin (judge panel round 16).
  const [draftError, setDraftError] = useState<unknown>(null);

  useEffect(() => {
    if (!demoId) return;
    api.demo(demoId).then((d) => {
      const p = d.predict;
      if (!p) return;
      setDemoTitle(d.title ?? demoId);
      setSourceRef(sourceReference(d));
      setSourceUntil(d.expires_at);
      setDate(p.date);
      if (p.family) {
        familyReq.current++;
        setFamily(p.family);
        setFamCheck(null);
      }
      setHts(p.product?.hts ?? "");
      if (p.product) {
        setProduct(p.product);
        setName(p.product.name);
        setTab("parts");
      } else {
        setTab("paste");
        setName(d.title ?? "");
      }
      setFacts(p.facts ?? "");
      if (d.plan?.economics) setEconomics(d.plan.economics);
      setExtra({ exclude_rulings: p.exclude_rulings, current_origin: p.current_origin, facts: p.product ? p.facts : undefined, baseline: p.product ? productSignature(p.product) : undefined });
    }, setError);
  }, [demoId]);

  useEffect(() => {
    if (!fromId || demoId) return;
    api.getCase(fromId).then((c) => {
      setName(c.product?.name || c.display_name || "");
      if (c.date) setDate(c.date);
      setFacts(c.facts ?? "");
      if (c.jurisdiction === "jp") {
        setMarket("jp");
        setMarketPicked(true);
        const preference = c.prediction?.japan_preference;
        const agreement = (preference?.agreement || c.japan?.agreement || "").toLowerCase();
        setJapanAgreement(supportedJapanAgreements.find((code) => code.toLowerCase() === agreement) ?? "");
        setJapanHts(c.japan?.hs || preference?.hs || "");
      }
      setHts(c.product?.hts ?? "");
      // The source case's family decides which planner groups exist. The old
      // default is motorised tools, which silently drops LED/LiDAR moves (#298).
      const sourceFamily = clonedFamily(c);
      if (sourceFamily) {
        familyReq.current++;
        setFamily(sourceFamily);
        setFamCheck(null);
        setFamilyTouched(true); // don't let a later BOM import reset it
      }
      if (c.product?.components?.length) {
        setProduct(c.product);
        setSourceRef(sourceReference(c));
        setSourceUntil(c.expires_at);
        setTab("parts");
        // From the rule check's links: land on the first part's HTS field,
        // the product's code or the plants once the parts table is drawn
        // (D363, #552).
        const jump = window.location.hash.slice(1);
        if (["field-part-hts-0", "field-good-hts", "field-plants"].includes(jump)) {
          setTimeout(() => {
            const el = document.getElementById(jump);
            el?.scrollIntoView?.({ block: "center" });
            (el?.matches("input, button") ? el : el?.querySelector<HTMLElement>("input, button"))?.focus();
          }, 0);
        }
      } else setTab("paste");
    }, setError);
  }, [fromId, demoId]);

  // "Turn into parts and plants": the engine drafts the tables from the
  // text (nothing saved); they open on the Parts and plants tab to check.
  // A listed family is picked as is; anything else is checked by the AI.
  const pickFamily = async (v: string) => {
    // Any newer choice, listed, None or custom, makes an older check obsolete.
    const req = ++familyReq.current;
    setFamilyTouched(true);
    if (v === "" || families.some((f) => f.id === v)) {
      setFamily(v);
      setFamCheck(null);
      return;
    }
    // Under 2 letters isn't sent; the check itself flags text that names
    // nothing ("jskdf"), so acronyms like "TV" or "LCD" still work.
    if ((v.match(/[a-z]/gi) ?? []).length < 2) {
      setFamCheck({ state: "unclear", typed: v });
      return;
    }
    setFamCheck({ state: "busy", typed: v });
    try {
      const { result: r } = await api.familyCheck({ text: v, product: product.components.length ? { ...product, name: name.trim() } : undefined });
      if (req !== familyReq.current) return;
      if (r.typed_unclear) {
        // Never credit a match to text that names nothing; the parts' family
        // is offered, not applied.
        setFamCheck({ state: "unclear", typed: v, family: r.family === "none" ? undefined : r.family, reason: r.reason });
      } else if (r.family === "none") {
        setFamily("");
        setFamCheck({ state: "none", typed: v, reason: r.reason });
      } else {
        const sure = r.confidence >= 0.6;
        if (sure) setFamily(r.family);
        setFamCheck({ state: "match", typed: v, family: r.family, confidence: r.confidence, reason: r.reason, applied: sure });
      }
    } catch {
      if (req !== familyReq.current) return;
      setFamCheck({ state: "error", typed: v, message: "Couldn't check that just now. Pick the closest family from the list, or choose None." });
    }
  };

  const draftParts = async () => {
    setDrafting({ since: Date.now() });
    setDraftError(null);
    try {
      const r = await api.extract({ facts, family: family || undefined, name: name.trim() || undefined });
      if (r.product) {
        captureSource(r);
        setProduct({ ...r.product, name: name.trim() || r.product.name });
        if (!name.trim() && r.product.name) setName(r.product.name);
        setExtra((x) => ({ ...x, facts, baseline: productSignature(r.product!) }));
        setDrafted(r.warnings ?? []);
        setDraftMedia(null);
        setTab("parts");
      }
    } catch (e) {
      setDraftError(e);
    } finally {
      setDrafting(null);
    }
  };

  const currentPrediction = (): PredictRequest => ({
    ...withSourceReference({}, sourceRef),
    source_expires_at: sourceUntil,
    ...predictBody({ date, tab, name, hts: japan ? "" : hts, family: japan ? "" : family, facts, product, extra }),
    economics: !japan && hasAnyMoney(economics) ? economics : undefined,
    jurisdiction: marketPicked ? market : undefined,
    japan: japan ? { agreement: japanAgreement, hs: japanHts.trim() } : undefined,
  });
  const refreshSource = async () => {
    setRefreshingSource(true);
    try {
      const reference = await api.uploadSource(freshSourceDraft(currentPrediction()));
      captureSource(reference);
      setError(null);
    } catch {
      setError(new Error("Couldn't refresh the reference. Your edits are kept. Sign in or re-upload the original."));
    } finally { setRefreshingSource(false); }
  };
  const submit = async () => {
    if (noCreate || !ready) return;
    setBusy(true);
    setBusySince(Date.now());
    setError(null);
    // display_name names the case on Cases home, so a pasted description
    // never shows there as truncated facts.
    // Facts and the demo's current origin ride along only while the parts
    // still match what they were taken from (#292).
    const body = currentPrediction();
    setStages([]);
    try {
      // Streams the steps when the backend has STREAM_PREDICT on; otherwise
      // answers plain JSON and the spinner alone shows progress.
      const c = await streamPredict(body, (s) =>
        setStages((xs) => (xs.some((x) => x.name === s.name) ? xs.map((x) => (x.name === s.name ? s : x)) : [...xs, s])),
      );
      if (demoId && c.id) rememberDemo(c.id, demoId);
      router.push(`/cases/${encodeURIComponent(c.id!)}/origin`);
    } catch (e) {
      setError(e);
      setBusy(false);
      setStages([]);
    }
  };

  // The main button says what's still missing instead of just looking off.
  // Each gap names the field to take the user to (18 Oct).
  let gap = findGap(tab, name, date, facts, product, imported !== null, importFailed);
  if (japan && !japanAgreement) gap = { field: "[data-field=japan-agreement]", message: copy.japan.needAgreement };
  else if (japan && !validJapanHS(japanHts)) gap = { field: "[data-field=japan-hts]", message: copy.japan.needTariffCode };
  const missing: string | null = gap?.message ?? null;
  const ready = missing === null;
  // Not ready: the button stays focusable and takes you to what's missing.
  const showMissing = () => {
    if (gap) flagField(gap.field, gap.message);
  };
  const tiers = unlocks(tab, facts, product, economics);
  // What "Suggest from earlier rulings" reads: the text, or the parts.
  const htsSource =
    tab === "paste"
      ? facts.trim().length > 20
        ? { facts }
        : null
      : product.components.some((c) => c.name.trim()) && (name.trim() || product.name.trim())
        ? { product: { ...product, name: name.trim() || product.name } }
        : null;
  const countries = [...new Set((product.plants ?? []).map((p) => p.country.trim()).filter(Boolean))];
  const groups = productGroups(product);

  return (
    <ActionSlotProvider>
      <CaseTabs current="product" reached={1} title={name || "New case"} followUps={!japan} />
      <Main>
        <div className="mb-4 flex flex-wrap items-center gap-4 text-[13px] text-dim">
          <Link href="/privacy" className="underline underline-offset-4">Privacy on</Link>
          {sourceRef && <button type="button" className="min-h-10 underline underline-offset-4" onClick={() => navigator.clipboard.writeText(sourceRef)}>Copy source ID for MCP</button>}
          {sourceRef && error != null && <button type="button" className="min-h-10 underline underline-offset-4" disabled={refreshingSource || busy} onClick={refreshSource}>{refreshingSource ? "Refreshing…" : "Refresh reference · keep edits"}</button>}
        </div>
        <div className="min-w-0 max-w-[1020px]">
          {viaBusiness ? (
            <BusinessIntro />
          ) : (
            <>
          <p className="eyebrow">{japan ? "Step 1 of 2" : "Step 1 of 4"} · Product{demoTitle && <> · demo: {demoTitle}</>}</p>
          <h1 className="mt-1 text-[28px] tracking-[-0.05em]">{copy.product.title}</h1>
          <p className="duo mt-1 max-w-[80ch] text-[13px] text-dim">
            {japan ? copy.japan.scope : copy.product.lede}{" "}
            {!demoId && (
              <Link href="/cases" className="text-ok underline underline-offset-2">
                Or load a demo.
              </Link>
            )}
          </p>
            </>
          )}

          {/* Three numbered sections, top to bottom in the order people fill
              them: name it, describe it, check what that unlocks and go. An
              import still fills the name. */}
          <SectionHead n={1} title="The product" />
          <div className={cx("mt-3 grid gap-4 sm:grid-cols-2", japan ? "lg:grid-cols-[minmax(0,1fr)_170px_200px]" : viaBusiness ? "lg:grid-cols-[minmax(0,1.3fr)_200px]" : "lg:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)_170px_200px]")}>
            <Field label={copy.product.name} help={askName && !name.trim() && !japan ? "Name the product as you would to CBP. It heads the ruling letter." : undefined}>
              {(id) => (
                <input
                  id={id}
                  data-field="name"
                  className={input}
                  value={name}
                  onChange={(e) => {
                    autoName.current = "";
                    setNameIsAuto(false);
                    setName(e.target.value);
                  }}
                  placeholder="e.g. Kobalt 12.5-amp heat gun"
                />
              )}
            </Field>
            {!viaBusiness && (
              <>
            {!japan && (
              <Field label={copy.product.family}>
                {(id) => (
                  <>
                    <Combobox
                      id={id}
                      className={input}
                      value={family}
                      onChange={pickFamily}
                      options={familyOptions}
                      placeholder="Search, or type your product type"
                      allowCustom
                      customLabel={(t) => `Check “${t}” with AI`}
                      customHint="finds the closest family"
                    />
                    {famCheck && (
                      <FamilyNote
                        check={famCheck}
                        onUse={(f) => {
                          familyReq.current++;
                          setFamily(f);
                          setFamilyTouched(true);
                          setFamCheck(famCheck.state === "match" ? { ...famCheck, applied: true } : null);
                        }}
                      />
                    )}
                  </>
                )}
              </Field>
            )}
            <Field label={copy.product.date} help={copy.product.dateHelp}>
              {(id) => <input id={id} data-field="date" type="date" className={cx(input, "tabular-nums")} value={date} onChange={(e) => setDate(e.target.value)} />}
            </Field>
              </>
            )}
            <Field label={copy.market.label}>
              {(id) => (
                <MarketPicker
                  id={id}
                  value={market}
                  onChange={(m) => {
                    setMarket(m);
                    setMarketPicked(true);
                  }}
                />
              )}
            </Field>
          </div>

          {viaBusiness && (
            <details className="mt-3 text-[13px] text-dim">
              <summary className="flex min-h-11 cursor-pointer items-center">More options for experts: product family, case date</summary>
              <div className="mt-2 grid gap-4 sm:grid-cols-2">
            {!japan && (
              <Field label={copy.product.family}>
                {(id) => (
                  <>
                    <Combobox
                      id={id}
                      className={input}
                      value={family}
                      onChange={pickFamily}
                      options={familyOptions}
                      placeholder="Search, or type your product type"
                      allowCustom
                      customLabel={(t) => `Check “${t}” with AI`}
                      customHint="finds the closest family"
                    />
                    {famCheck && (
                      <FamilyNote
                        check={famCheck}
                        onUse={(f) => {
                          familyReq.current++;
                          setFamily(f);
                          setFamilyTouched(true);
                          setFamCheck(famCheck.state === "match" ? { ...famCheck, applied: true } : null);
                        }}
                      />
                    )}
                  </>
                )}
              </Field>
            )}
            <Field label={copy.product.date} help={copy.product.dateHelp}>
              {(id) => <input id={id} data-field="date" type="date" className={cx(input, "tabular-nums")} value={date} onChange={(e) => setDate(e.target.value)} />}
            </Field>
              </div>
            </details>
          )}

          {japan && (
            <div className="mt-4 grid gap-4 sm:grid-cols-2">
              <Field label={copy.japan.agreement}>
                {(id) => (
                  <select
                    id={id}
                    data-field="japan-agreement"
                    className={cx(input, "min-w-0")}
                    value={japanAgreement}
                    aria-required
                    onChange={(e) => setJapanAgreement(e.target.value)}
                  >
                    <option value="">{copy.japan.chooseAgreement}</option>
                    {supportedJapanAgreements.map((code) => (
                      <option key={code} value={code}>{japanAgreements[code]}</option>
                    ))}
                  </select>
                )}
              </Field>
              <Field label={japanTariffEditions[japanAgreement] ? copy.japan.tariffCodeFor(japanTariffEditions[japanAgreement]) : copy.japan.tariffCode}>
                {(id) => (
                  <input
                    id={id}
                    data-field="japan-hts"
                    className={input}
                    inputMode="decimal"
                    placeholder="e.g. 6403.99"
                    value={japanHts}
                    aria-required
                    onChange={(e) => setJapanHts(e.target.value)}
                  />
                )}
              </Field>
            </div>
          )}

          <SectionHead n={2} title="Describe it" hint={japan ? undefined : "Parts and plants unlock the plan search."} />
          {/* ARIA tabs (#99): one Tab stop, arrow keys move between tabs. */}
          <div role="tablist" aria-label="How to describe the product" className="mt-3 inline-flex flex-wrap border border-edge bg-sheet">
            {tabOrder.map((t) => (
              <button
                key={t}
                id={`step1-tab-${t}`}
                role="tab"
                type="button"
                aria-selected={tab === t}
                aria-controls="step1-panel"
                tabIndex={tab === t ? 0 : -1}
                onClick={() => setTab(t)}
                onKeyDown={(e) => {
                  const i = tabOrder.indexOf(t);
                  const next =
                    e.key === "ArrowRight" ? tabOrder[(i + 1) % tabOrder.length]
                    : e.key === "ArrowLeft" ? tabOrder[(i + tabOrder.length - 1) % tabOrder.length]
                    : e.key === "Home" ? tabOrder[0]
                    : e.key === "End" ? tabOrder[tabOrder.length - 1]
                    : null;
                  if (!next) return;
                  e.preventDefault();
                  setTab(next);
                  document.getElementById(`step1-tab-${next}`)?.focus();
                }}
                className={cx("min-h-10 px-4 text-[13px]", tab === t ? "bg-ink text-paper" : "text-body hover:bg-wash")}
              >
                {viaBusiness ? businessTabs[t] : copy.product.tabs[t]}
              </button>
            ))}
          </div>

          {drafted && tab === "parts" && (
            <div role={draftMedia ? "status" : undefined} className="mt-5 border border-ask-line bg-ask-wash px-4 py-3 text-[13px]">
              <p className="font-medium text-ask">{draftMedia ? mediaBanner(draftMedia.simulated) : "Drafted from your text. Check these before you continue."}</p>
              {drafted.length > 0 && (
                <ul className="duo mt-1.5 flex list-disc flex-col gap-1 pl-5 text-ask">
                  {drafted.map((w) => (
                    <li key={w}>{w}</li>
                  ))}
                </ul>
              )}
            </div>
          )}

          <div className="mt-5" role="tabpanel" id="step1-panel" aria-labelledby={`step1-tab-${tab}`}>
            {tab === "parts" && (
              <PartsEditor
                product={product}
                family={japan ? undefined : family}
                economics={japan ? undefined : economics}
                onChange={setProduct}
                name={name}
                suggestions={partsSugg}
                onSuggestions={japan ? undefined : setPartsSugg}
                goodHts={hts}
                onGoodHts={(v) => {
                  autoHts.current = false;
                  setHts(v);
                }}
              />
            )}
            {tab === "paste" && (
              <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_280px]">
                <Field label={japan ? copy.japan.facts : copy.product.facts}>
                  {(id) => (
                    <div className="border border-edge bg-white shadow-[4px_4px_0_var(--shadow)] focus-within:border-ok">
                      <textarea
                        id={id}
                        className="duo block min-h-[320px] w-full resize-y bg-transparent px-4 py-3.5 text-[13.5px] leading-[1.7] outline-none placeholder:text-faint"
                        maxLength={12000}
                        value={facts}
                        placeholder={japan ? copy.japan.factsExample : "Each heat gun is assembled in Thailand using 24 components sourced from China and Thailand. The main housing, front cover and heating element are produced in Thailand…"}
                        onChange={(e) => setFacts(e.target.value)}
                        aria-describedby={`${id}-count`}
                      />
                      <div className="flex items-center justify-between gap-3 border-t border-dashed border-guide px-4 py-2 text-[11.5px] text-dim">
                        <span className="duo">{japan ? copy.japan.factsHelp : copy.product.factsHelp}</span>
                        <span id={`${id}-count`} className="shrink-0 tabular-nums">
                          {facts.length.toLocaleString("en-US")} / 12,000
                        </span>
                      </div>
                    </div>
                  )}
                </Field>
                <aside className="self-start border border-line bg-sheet px-4 py-3.5 text-[12.5px] lg:mt-6">
                  <p className="eyebrow mb-2">What helps</p>
                  <ul className="duo flex list-disc flex-col gap-1.5 pl-4 text-body">
                    <li>What the product is and what it does.</li>
                    <li>Every part and the country it&apos;s made in.</li>
                    <li>What happens in each country, step by step: moulding, winding, soldering, assembly, testing.</li>
                    {japan ? <li>Include the tariff code for each material, where known.</li> : <li>Write it like a ruling request to CBP. A ruling&apos;s own text works.</li>}
                  </ul>
                </aside>
              </div>
            )}
            {tab === "bom" && (
              <BomImport
                name={nameIsAuto ? "" : name}
                family={!japan && familyTouched ? family : ""}
                draftFamily={family}
                onDrafted={(r) => {
                  captureSource(r);
                  if (r.product.family && !familyTouched) {setFamily(r.product.family);autoFamily.current=true;}
                  // An image or scan was read into a draft (nothing saved, nothing
                  // predicted). It opens in Parts and plants with a note to check it.
                  setProduct(r.product);
                  const read = r.product.name;
                  if (read) {
                    // As for a BOM: a name the user typed stays; an empty or
                    // filled-in name takes the one read from the document.
                    const userTyped = !autoName.current && name.trim() !== "";
                    const prevAuto = autoName.current;
                    setName((n) => (!n.trim() || n === prevAuto ? read : n));
                    if (!userTyped) {
                      autoName.current = read;
                      setNameIsAuto(true);
                    }
                  }
                  setExtra((x) => ({ ...x, facts: undefined, baseline: undefined }));
                  // The banner itself says a draft is simulated; do not repeat it.
                  setDrafted((r.warnings ?? []).filter((w) => !(r.simulated && w.startsWith("Simulated draft:"))));
                  setDraftMedia({ simulated: Boolean(r.simulated) });
                  setImportFailed(false);
                  setTab("parts");
                }}
                onPicked={(guess) => {
                  setSourceRef(undefined);
                  setSourceUntil(undefined);
                  // A new file starts clean: what the last import filled goes,
                  // what the user typed or chose stays (18 Oct).
                  if (!name.trim() || name === autoName.current) {
                    setName(guess);
                    autoName.current = guess;
                    setNameIsAuto(Boolean(guess));
                  }
                  if (autoFamily.current && !familyTouched) {
                    familyReq.current++;
                    setFamily("motorised_tools_small_appliances");
                    setFamCheck(null);
                  }
                  lookup.current++;
                  familyAtPick.current = familyReq.current;
                  if (autoHts.current) setHts("");
                  if (autoEcon.current) setEconomics(undefined);
                  autoFamily.current = autoHts.current = autoEcon.current = false;
                  setImported(null);
                  setProduct(emptyProduct);
                  setAutoFilled(null);
                  setFilled(null);
                  setImportFailed(false);
                  setDrafted(null);
                  setDraftMedia(null);
                }}
                onFailed={() => setImportFailed(true)}
                imported={imported}
                onImported={(r) => {
                  captureSource(r);
                  setImported(r);
                  setProduct(r.product);
                  // Contract (#346): BomImport only calls this for the latest
                  // upload. The family it suggests applies only if no family
                  // choice was made since the file was picked (#351); when it
                  // does, it also ends any check still running.
                  const familyFree = familyReq.current === familyAtPick.current;
                  if (r.family && familyFree) {
                    familyReq.current++;
                    familyAtPick.current = familyReq.current;
                    setFamily(r.family);
                    setFamCheck(null);
                  }
                  // Name and family the file (or the AI) filled in (18 Oct).
                  const how = (src?: string) => (src === "ai" ? "suggested by AI from the parts" : "from your file");
                  const said: string[] = [];
                  if (r.product.name && r.name_source) {
                    const filledName = r.product.name;
                    // Typed while the file was importing: the user's name stays.
                    const userTyped = !autoName.current && name.trim() !== "";
                    // Read now: React runs the updater later, after the ref changes below.
                    const prevAuto = autoName.current;
                    setName((n) => (!n.trim() || n === prevAuto ? filledName : n));
                    if (!userTyped) {
                      autoName.current = filledName;
                      setNameIsAuto(true);
                    }
                    said.push(`Product name “${filledName}”, ${r.name_source === "file_name" ? "from the file's name" : how(r.name_source)}.`);
                  }
                  if (!japan && r.family && familyFree && (r.family_source === "file" || r.family_source === "ai")) {
                    autoFamily.current = true;
                    said.push(`Product family ${familyName(r.family)}, ${how(r.family_source)}${r.family_reason ? `: ${r.family_reason}` : "."}`);
                  }
                  setAutoFilled(said.length ? said : null);
                  // Money from the file, then duty from the HTS (#235).
                  // The money as it is now (reset when the file was picked), not
                  // as it was when the upload started.
                  const base = econRef.current;
                  const fromFile = r.economics ? { ...(base ?? {}), ...r.economics } : base;
                  if (r.product.hts) {
                    const code = r.product.hts;
                    setHts((h) => (h.trim() ? h : code));
                    autoHts.current = true;
                  }
                  if (r.economics) {
                    setEconomics(fromFile);
                    autoEcon.current = true;
                  }
                  setFilled(null);
                  const mine = ++lookup.current;
                  if (!japan) void prefillMoney({ ...r.product, name: r.product.name || "Product" }, fromFile, r.economics_sources).then(({ economics: e, filled: f }) => {
                    if (lookup.current !== mine) return; // a newer file, or the page is gone
                    if (e && e !== fromFile) {
                      // Rates land on the money as it is now, blank countries only.
                      setEconomics(mergeDutyPrefill(econRef.current ?? { illustrative: true }, fromFile, e));
                      autoEcon.current = true;
                    }
                    setFilled(f);
                    if (f.htsSuggested && f.hts) {
                      const code = f.hts;
                      setHts((h) => h || code);
                      autoHts.current = true;
                    }
                  });
                  // The file name ("heatgun bom") is no product name and would
                  // land in the ruling letter (#85): ask for one instead.
                  if (!name.trim() && !autoName.current && !(r.product.name && r.name_source)) {
                    setAskName(true);
                    setTimeout(() => document.querySelector<HTMLElement>("[data-field=name]")?.focus(), 0);
                  }
                }}
                onEdit={() => setTab("parts")}
                onUseText={(text) => {
                  setFacts(text.slice(0, 12000));
                  setTab("paste");
                }}
              />
            )}
          </div>

          {!japan && (
            <div className="mt-6">
              <HtsField
                inputId="field-good-hts"
                value={hts}
                onChange={(v) => {
                  autoHts.current = false;
                  setHts(v);
                }}
                source={htsSource}
                inputClass={input}
                onNeedSource={showMissing}
                help={
                  tab === "paste"
                    ? "Sets duty rates for the plan, once the case has parts and plants. Optional."
                    : "Sets duty rates for the plan. Optional."
                }
              />
            </div>
          )}

          {!japan && (
            <>
              <SectionHead n={3} title="Check and go" />
              <ul aria-label="What this input unlocks" className="mt-3 grid border border-edge bg-sheet shadow-[4px_4px_0_var(--shadow)] sm:grid-cols-3">
                {tiers.map((t, i) => (
                  <li key={t.key} className={cx("flex gap-3 px-4 py-3.5", i > 0 && "border-t border-dashed border-guide sm:border-l sm:border-t-0")}>
                    <span
                      aria-hidden="true"
                      className={cx(
                        "mt-0.5 inline-grid size-4 shrink-0 place-items-center border text-[11px] leading-none",
                        t.state === "done" ? "border-ok bg-ok text-white" : t.state === "limited" ? "border-ask text-ask" : "border-edge",
                      )}
                    >
                      {t.state === "done" ? "✓" : t.state === "limited" ? "!" : ""}
                    </span>
                    <div className="min-w-0 text-[12.5px]">
                      <p className="font-medium text-ink">
                        {t.label}
                        <span className="sr-only">: {t.state === "done" ? "ready" : t.state === "limited" ? "limited" : "not yet"}</span>
                      </p>
                      <p className={cx("duo mt-0.5", t.state === "done" ? "text-ok" : t.state === "limited" ? "text-ask" : "text-dim")}>{t.note}</p>
                      {t.key === "plan" && tab === "paste" && (
                        <button
                          type="button"
                          onClick={draftParts}
                          disabled={facts.trim().length <= 20 || drafting !== null}
                          className="mt-2 inline-flex min-h-8 items-center gap-1.5 border border-ok bg-white px-2.5 text-[12px] text-ok shadow-[2px_2px_0_var(--shadow)] hover:bg-ok-wash disabled:cursor-not-allowed disabled:border-line disabled:text-dim disabled:shadow-none"
                        >
                          {drafting ? (
                            <>
                              Drafting… <Elapsed since={drafting.since} />
                            </>
                          ) : (
                            "Turn into parts and plants"
                          )}
                        </button>
                      )}
                      {t.key === "money" && (
                        <button type="button" onClick={() => setMoneyOpen(true)} className="mt-2 min-h-7 text-[12px] text-ok hover:underline">
                          {hasAnyMoney(economics) ? "Edit money inputs" : "+ Add money inputs"}
                        </button>
                      )}
                    </div>
                  </li>
                ))}
              </ul>
              {autoFilled && tab === "bom" && (
                <div role="status" className="mt-3 border border-ok bg-ok-wash px-4 py-3 text-[12.5px] leading-relaxed">
                  <p className="font-medium text-ink">Filled in from your BOM · check above and change anything</p>
                  <ul className="mt-1 text-body">
                    {autoFilled.map((s) => (
                      <li key={s}>{s}</li>
                    ))}
                  </ul>
                </div>
              )}
              {filled && tab === "bom" && <PrefillNote f={filled} onEdit={() => setMoneyOpen(true)} className="mt-3" />}
              {tab !== "paste" && product.components.length > 0 && (
                <p className="mt-3 text-[12px] text-dim">
                  {product.components.length} components · {product.operations?.length ?? 0} operations · {product.plants?.length ?? 0} plants · {groups.length} groups to move
                </p>
              )}

            </>
          )}

          {draftError && tab === "paste" ? (
            <div className="mt-3">
              <ErrorBox error={draftError} onRetry={facts.trim().length > 20 && drafting === null ? draftParts : undefined} lead="Drafting parts and plants didn't work." />
            </div>
          ) : null}
          {error ? (
            <div className="mt-6">
              <ErrorBox error={error} onRetry={submit} />
            </div>
          ) : null}
          {/* Step 1 is a form: its action sits after the fields, not above the heading. */}
          <div className="mt-8 flex flex-wrap items-center gap-3 border-t border-line pt-4">
            {!japan && <Next>{busy ? "Finding the likely origin. Progress is shown below." : missing ? "Describe the product, then find its likely origin." : "Find the likely origin. Progress is shown below."}</Next>}
            <div className="ml-auto flex items-center gap-3">
              {!busy && missing ? (
                <span id="go-why" className="text-[13px] text-dim">
                  {missing}
                </span>
              ) : null}
              {/* Busy keeps the dark button (a grey one reads as broken) and ignores clicks. */}
              <Button disabled={noCreate} title={noCreate ? VIEWER_REASON : undefined} onClick={busy ? undefined : ready ? submit : showMissing} aria-busy={busy || undefined} aria-disabled={!busy && !ready} aria-describedby={busy ? "go-status" : missing ? "go-why" : undefined}>
                {busy ? (
                  <>
                    <span className="size-2 rotate-45 bg-paper motion-safe:animate-pulse" aria-hidden="true" />
                    Finding… <Elapsed since={busySince} />
                  </>
                ) : (
                  <>{japan ? copy.japan.check : viaBusiness ? "Find the likely country" : copy.product.go} →</>
                )}
              </Button>
            </div>
          </div>
          {busy && <PredictStatus since={busySince} date={date} stages={stages} japan={japan} />}
        </div>
      </Main>
      {/* The same action in the top bar, where every other step has its main
          button; a loaded demo is a long form (#179). From up there, show the
          progress panel at the bottom once it starts. */}
      <Footer>
        <Button
          disabled={noCreate}
          onClick={() => {
            if (!busy) (ready ? submit : showMissing)();
            requestAnimationFrame(() => document.getElementById(busy || ready ? "go-status" : "go-why")?.scrollIntoView({ behavior: "smooth", block: "center" }));
          }}
          aria-busy={busy || undefined}
          aria-disabled={!busy && !ready}
          title={noCreate ? VIEWER_REASON : !busy && missing ? missing : undefined}
        >
          {busy ? (
            <>
              <span className="size-2 rotate-45 bg-paper motion-safe:animate-pulse" aria-hidden="true" />
              Finding… <Elapsed since={busySince} />
            </>
          ) : (
            <>{japan ? copy.japan.check : viaBusiness ? "Find the likely country" : copy.product.go} →</>
          )}
        </Button>
      </Footer>
      {!japan && moneyOpen && (
        <MoneyDrawer
          value={economics}
          product={product}
          countries={countries}
          serverError={opsErrorText(error)}
          onClose={() => setMoneyOpen(false)}
          onSave={(e) => {
            autoEcon.current = false;
            setEconomics(e);
            setMoneyOpen(false);
          }}
        />
      )}
    </ActionSlotProvider>
  );
}

// Inputs read as drawing-sheet fields: a firm edge on white, a blue edge and
// a hard offset shadow when focused (the focus ring stays for keyboards).
// focus-within, not focus: tabbing to the month, day or year part of a date
// field focuses a part inside it, which only :focus-within matches.
const input =
  "h-11 w-full rounded-[2px] border border-edge bg-white px-3.5 text-[13.5px] text-ink placeholder:text-faint transition-shadow focus-within:border-ok focus-within:shadow-[3px_3px_0_var(--shadow)] focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-accent";

// Table cells edit in place: quiet until hovered or focused.
const cell =
  "h-9 w-full rounded-[2px] border border-transparent bg-transparent px-2 text-[13px] text-ink placeholder:text-faint hover:border-line focus:border-ok focus:bg-white";

// While the prediction runs: what the engine is doing, how long it usually
// takes, and a plain note if it runs long, so a quiet screen never reads as
// a stuck one (#144).
function PredictStatus({ since, date, stages, japan }: { since: number; date: string; stages: PredictStage[]; japan: boolean }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const secs = Math.max(0, Math.round((now - since) / 1000));
  const slow = secs >= 60;
  return (
    <div id="go-status" role="status" aria-live="polite" className={cx("mt-4 border px-4 py-3.5 text-[13px]", slow ? "border-ask-line bg-ask-wash" : "border-ok bg-ok-wash")}>
      <p className={cx("flex items-center gap-2 font-medium", slow ? "text-ask" : "text-ok")}>
        <span className={cx("size-2 rotate-45 motion-safe:animate-pulse", slow ? "bg-ask" : "bg-ok")} aria-hidden="true" />
        {slow ? "Taking longer than usual. Still working." : japan ? copy.japan.checking : "Working on it. Progress is shown below."}
        <span className="ml-auto font-normal tabular-nums text-dim" aria-hidden="true">
          {secs} s
        </span>
      </p>
      <div className="relative mt-2.5 h-1 overflow-hidden bg-white" aria-hidden="true">
        <div className={cx("absolute inset-y-0 w-1/3 motion-safe:animate-[slide_1.6s_ease-in-out_infinite]", slow ? "bg-ask" : "bg-ok")} />
      </div>
      {/* The backend streams its real steps (D71); until the first arrives,
          say what they will be. */}
      {japan ? null : stages.length > 0 ? (
        <StageList stages={stages} />
      ) : (
        <ol className="duo mt-3 flex list-decimal flex-col gap-1 pl-5 text-body">
          <li>Reading your product: each part, where it is made, what each plant does.</li>
          <li>Finding earlier CBP rulings dated before {date || "the case date"} on similar products.</li>
          <li>Weighing those rulings to predict the origin CBP would likely assign.</li>
        </ol>
      )}
      <p className="duo mt-2 text-xs text-dim">
        {slow ? "The model may be busy. You can keep waiting; if it fails, an error with a retry appears here." : "You will be taken to the result when it is ready."}
      </p>
    </div>
  );
}

// A numbered section heading for Step 1's form, so the order to fill it in
// is visible at a glance.
function SectionHead({ n, title, hint }: { n: number; title: string; hint?: string }) {
  return (
    <div className="mt-9 flex items-baseline gap-3 border-t border-line pt-5">
      <span aria-hidden="true" className="inline-grid size-6 shrink-0 translate-y-1 place-items-center rounded-full border border-ink text-[12px] text-ink">
        {n}
      </span>
      <div className="min-w-0">
        <h2 className="text-[15px] font-medium text-ink">
          <span className="sr-only">{n}. </span>
          {title}
        </h2>
        {hint && <p className="duo text-[12.5px] text-dim">{hint}</p>}
      </div>
    </div>
  );
}

// The analysis steps as the backend streams them (D71): running steps
// pulse, finished ones show how long they took. The router runs beside
// precedents and engine, so two can be running at once.
function StageList({ stages }: { stages: PredictStage[] }) {
  return (
    <ol aria-label="Analysis steps" aria-live="polite" className="mt-3 grid gap-1 text-[13px]">
      {stages.map((s) => (
        <li key={s.name} className="flex items-center gap-2">
          <span
            aria-hidden="true"
            className={cx("size-2 shrink-0 rotate-45", s.status === "done" ? "bg-ok" : "animate-pulse border border-ok motion-reduce:animate-none")}
          />
          <span className={cx("min-w-0 flex-1", s.status === "done" ? "text-body" : "text-dim")}>{copy.product.stages[s.name] ?? s.name}</span>
          <span className="font-mono text-[12px] text-dim">
            {s.status === "done" ? `${(s.ms / 1000).toFixed(1)} s` : <span className="sr-only">running</span>}
          </span>
        </li>
      ))}
    </ol>
  );
}

function Field({ label, help, children }: { label: string; help?: string; children: (id: string) => ReactNode }) {
  const id = useId();
  return (
    <div>
      <label htmlFor={id} className="block text-[12.5px] text-body">
        {label}
      </label>
      <div className="mt-1.5">{children(id)}</div>
      {help && <p className="duo mt-1.5 text-[11.5px] text-dim">{help}</p>}
    </div>
  );
}

// Plant IDs are made for the user ("p1", "p2", …) and never shown. A new id
// skips every id a plant, part or step already holds, plus every id with a
// yearly cost in the money inputs (#372). Removing a plant leaves those costs
// behind, so reusing its id would silently give a later plant its costs.
function plantId(product: Product, economics?: Economics) {
  const taken = new Set<string>();
  for (const p of product.plants ?? []) taken.add(p.id);
  for (const c of product.components) if (c.plant) taken.add(c.plant);
  for (const o of product.operations ?? []) if (o.plant) taken.add(o.plant);
  for (const row of Object.values(economics?.group_costs ?? {})) for (const id of Object.keys(row)) taken.add(id);
  let n = (product.plants ?? []).length + 1;
  while (taken.has(`p${n}`)) n++;
  return `p${n}`;
}

export function PartsEditor({
  product,
  family,
  economics,
  onChange,
  name = "",
  goodHts = "",
  onGoodHts,
  suggestions = null,
  onSuggestions,
}: {
  product: Product;
  family?: string;
  economics?: Economics;
  onChange: (p: Product) => void;
  // For the per-part code suggestions (D380): the case name and the
  // product's own code, which the suggestion can fill when the user accepts it.
  name?: string;
  goodHts?: string;
  onGoodHts?: (hts: string) => void;
  // Held by the caller, so this editor stays a plain function of its props.
  suggestions?: PartsSuggestions | null;
  onSuggestions?: (s: PartsSuggestions | null) => void;
}) {
  const sugg = suggestions;
  const plants = product.plants ?? [];
  const ops = product.operations ?? [];
  const setPlants = (p: Plant[]) => onChange({ ...product, plants: p });
  const setComps = (c: Component[]) => onChange({ ...product, components: c });
  const setOps = (o: Operation[]) => onChange({ ...product, operations: o });
  const groups = [...new Set([...groupSuggestions(family), ...[...product.components, ...ops].map((x) => x.group).filter((g): g is string => Boolean(g))])];
  const plantOptions: ComboOption[] = [
    { value: "", label: "A supplier not listed" },
    ...plants.map((p) => ({ value: p.id, label: `${p.name || "Unnamed plant"}${p.country ? ` · ${p.country}` : ""}` })),
  ];
  // Removing a plant takes its references with it: a part keeps where it is
  // made (made_in) but loses the plant, and a step is left unassigned for the
  // user to give another plant. Nothing is moved to a different plant for them.
  const removePlant = (i: number) => {
    const gone = plants[i]?.id;
    onChange({
      ...product,
      plants: plants.filter((_, j) => j !== i),
      components: product.components.map((c) => (c.plant === gone ? { ...c, plant: undefined } : c)),
      ...(product.operations ? { operations: ops.map((o) => (o.plant === gone ? { ...o, plant: "" } : o)) } : {}),
    });
  };
  const groupOptions: ComboOption[] = [{ value: "", label: "None" }, ...groups.map((g) => ({ value: g, label: groupName(g, family) }))];
  // Picking where a part is made fills its country from the plant.
  const pickPlant = (i: number, id: string) => {
    const pl = plants.find((p) => p.id === id);
    setComps(product.components.map((c, j) => (j === i ? { ...c, plant: id || undefined, made_in: pl?.country || c.made_in } : c)));
  };
  // A name typed into "Made at" or "At plant" that isn't a plant yet becomes
  // one (18 Oct), in a single change so the new plant and its use land
  // together. A name that matches a plant reuses it.
  const plantByName = (v: string) => plants.find((p) => p.id === v || (p.name ?? "").trim().toLowerCase() === v.trim().toLowerCase());
  const newPlant = (name: string, country: string): Plant => ({ id: plantId(product, economics), name: name.trim(), country, capabilities: [] });
  const madeAt = (i: number, v: string) => {
    const known = v === "" ? undefined : plantByName(v);
    if (v === "" || known) return pickPlant(i, known?.id ?? "");
    const pl = newPlant(v, product.components[i]?.made_in ?? "");
    onChange({ ...product, plants: [...plants, pl], components: product.components.map((c, j) => (j === i ? { ...c, plant: pl.id } : c)) });
  };
  const opAt = (i: number, v: string) => {
    const known = plantByName(v);
    if (known) return setOps(ops.map((x, j) => (j === i ? { ...x, plant: known.id } : x)));
    const pl = newPlant(v, "");
    onChange({ ...product, plants: [...plants, pl], operations: ops.map((x, j) => (j === i ? { ...x, plant: pl.id } : x)) });
  };

  return (
    <div className="flex min-w-0 flex-col gap-6">
      <Panel id="field-plants" className="min-w-0">
        <PanelHead right={plants.length ? `${plants.length} plants` : undefined}>Plants</PanelHead>
        {plants.length === 0 && <p className="duo mb-1 text-[13px] text-dim">Where the product, or any part of it, is made: your plants and your suppliers.</p>}
        <ul className="flex flex-col gap-3">
          {plants.map((p, i) => (
            <li key={p.id} className="border border-line bg-white p-3">
              <div className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]">
                <input
                  id={`field-plant-name-${i}`}
                  aria-label="Plant name"
                  placeholder="Plant name, e.g. Rayong plant"
                  className={cell}
                  value={p.name ?? ""}
                  onChange={(e) => setPlants(plants.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))}
                />
                <Combobox
                  id={`field-plant-country-${i}`}
                  ariaLabel="Plant country"
                  placeholder="Search a country"
                  className={cell}
                  value={p.country}
                  onChange={(v) => setPlants(plants.map((x, j) => (j === i ? { ...x, country: v } : x)))}
                  options={countryOptions}
                  allowCustom
                  flags
                />
                <RemoveButton label={`Remove ${p.name || "plant"}`} onClick={() => removePlant(i)} />
              </div>
              <fieldset className="mt-2.5">
                <legend className="text-[11px] text-dim">Could also make (used by the plan search)</legend>
                <div className="mt-1.5 flex flex-wrap gap-1.5">
                  {groups.map((g) => {
                    const on = (p.capabilities ?? []).includes(g);
                    return (
                      <button
                        key={g}
                        type="button"
                        aria-pressed={on}
                        onClick={() =>
                          setPlants(plants.map((x, j) => (j === i ? { ...x, capabilities: on ? (x.capabilities ?? []).filter((c) => c !== g) : [...(x.capabilities ?? []), g] } : x)))
                        }
                        className={cx("min-h-7 rounded-[2px] border px-2 text-xs", on ? "border-ok bg-ok-wash text-ok" : "border-line text-dim hover:text-ink")}
                      >
                        {on ? "✓ " : ""}
                        {groupName(g, family)}
                      </button>
                    );
                  })}
                </div>
              </fieldset>
            </li>
          ))}
        </ul>
        <AddButton onClick={() => setPlants([...plants, { id: plantId(product, economics), name: "", country: "", capabilities: [] }])}>+ Add a plant</AddButton>
      </Panel>

      <Panel className="min-w-0">
        <PanelHead right={product.components.length ? `${product.components.length} parts` : undefined}>Parts</PanelHead>
        {product.components.length === 0 && <p className="duo mb-1 text-[13px] text-dim">Each component and where it&apos;s made.</p>}
        {onSuggestions && <PartsHtsBar product={product} name={name} goodHts={goodHts} onGoodHts={onGoodHts} onChange={onChange} value={sugg} setValue={onSuggestions} />}
        {product.components.length > 0 && (
          <div className="relative overflow-x-auto">
            <table className="w-full min-w-[760px] border-collapse text-sm">
              <thead>
                <tr>
                  {["Part", "Made at", "Country", "HTS (optional)", "Group"].map((h) => (
                    <th key={h} scope="col" className="pb-2 pr-2 text-left text-[11px] font-medium uppercase tracking-[0.08em] text-dim">
                      {h}
                    </th>
                  ))}
                  <th className="w-8">
                    <span className="sr-only">Remove</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {product.components.map((c, i) => {
                  const cands = suggestionFor(sugg, i, c);
                  return (
                    <Fragment key={i}>
                      <tr>
                        <td className="py-1 pr-2">
                          <input id={`field-part-name-${i}`} aria-label="Part name" placeholder="e.g. electric motor" className={cell} value={c.name} onChange={(e) => setComps(product.components.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))} />
                        </td>
                        <td className="py-1 pr-2">
                          <Combobox
                            ariaLabel="Made at"
                            placeholder="Search or add a supplier"
                            className={cell}
                            value={c.plant ?? ""}
                            onChange={(v) => madeAt(i, v)}
                            options={plantOptions}
                            allowCustom
                            customLabel={(t) => `Add “${t}” as a new supplier`}
                            customHint="adds it to Plants"
                          />
                        </td>
                        <td className="py-1 pr-2">
                          <Combobox
                            id={`field-part-country-${i}`}
                            ariaLabel="Country it's made in"
                            placeholder="Search a country"
                            className={cell}
                            value={c.made_in}
                            onChange={(v) => setComps(product.components.map((x, j) => (j === i ? { ...x, made_in: v } : x)))}
                            options={countryOptions}
                            allowCustom
                            flags
                          />
                        </td>
                        <td className="py-1 pr-2">
                          {/* Only the 19 CFR 102.20 rule check reads a part's
                              code (D363); it is not part of the facts. A typed
                              code drops the other suggested codes (D430). */}
                          <input
                            id={`field-part-hts-${i}`}
                            aria-label={`HTS code of ${c.name || "this part"} (optional)`}
                            placeholder="e.g. 7616.99"
                            inputMode="decimal"
                            className={cx(cell, "w-[7.5rem]")}
                            value={c.hts ?? ""}
                            onChange={(e) => setComps(product.components.map((x, j) => (j === i ? { ...x, hts: e.target.value.trim() ? e.target.value : undefined, hts_alternatives: undefined } : x)))}
                          />
                        </td>
                        <td className="py-1 pr-2">
                          <Combobox
                            ariaLabel="Operation group"
                            placeholder="Search groups"
                            className={cell}
                            value={c.group ?? ""}
                            onChange={(v) => setComps(product.components.map((x, j) => (j === i ? { ...x, group: v || undefined } : x)))}
                            options={groupOptions}
                          />
                        </td>
                        <td>
                          <RemoveButton label={`Remove ${c.name || "part"}`} onClick={() => setComps(product.components.filter((_, j) => j !== i))} />
                        </td>
                      </tr>
                      {cands && (
                        <PartSuggestionRow
                          colSpan={6}
                          cands={cands}
                          value={c.hts ?? ""}
                          label={c.name}
                          onUse={(code) => setComps(product.components.map((x, j) => (j === i ? withSuggested(x, code, cands) : x)))}
                        />
                      )}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
        <AddButton id="field-add-part" onClick={() => setComps([...product.components, { name: "", made_in: "" }])}>
          + Add a part
        </AddButton>
      </Panel>

      <details className="border border-line bg-sheet px-5 py-3" open={ops.length > 0}>
        <summary className="cursor-pointer text-[13px] text-dim">Operations at each plant (optional){ops.length ? ` · ${ops.length} steps` : ""}</summary>
        {/* What a processing step is, in plain words (18 Oct). */}
        <p className="duo mt-2 max-w-[80ch] text-[12.5px] text-body">
          A processing step is work done at a plant rather than a part bought in, for example &ldquo;wind the motor coils&rdquo;, &ldquo;solder the circuit board&rdquo; or
          &ldquo;assemble, test and pack&rdquo;. CBP weighs where this work happens when it decides origin, so listing it makes the prediction more accurate. Give each step the
          plant that does it and, if it belongs to one, the group it would move with in a plan.
        </p>
        <ul className="mt-3 flex flex-col gap-2">
          {ops.map((o, i) => (
            <li key={i} className="grid gap-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)_auto]">
              <input id={`field-op-name-${i}`} aria-label="Processing step" placeholder="e.g. solder, test and pack" className={cell} value={o.name} onChange={(e) => setOps(ops.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))} />
              <Combobox
                id={`field-op-plant-${i}`}
                ariaLabel="At plant"
                placeholder="Search or add a plant"
                className={cell}
                value={o.plant}
                onChange={(v) => opAt(i, v)}
                options={plantOptions.filter((x) => x.value)}
                allowCustom
                customLabel={(t) => `Add “${t}” as a new plant`}
                customHint="adds it to Plants"
              />
              <Combobox
                ariaLabel="Operation group"
                placeholder="Search groups"
                className={cell}
                value={o.group ?? ""}
                onChange={(v) => setOps(ops.map((x, j) => (j === i ? { ...x, group: v || undefined } : x)))}
                options={groupOptions}
              />
              <RemoveButton label="Remove step" onClick={() => setOps(ops.filter((_, j) => j !== i))} />
            </li>
          ))}
        </ul>
        {plants.length > 0 ? <AddButton onClick={() => setOps([...ops, { name: "", plant: plants[0].id }])}>+ Add a processing step (work done at a plant)</AddButton> : <p className="mt-2 text-xs text-dim">Add a plant first.</p>}
      </details>
    </div>
  );
}

function AddButton({ onClick, children, id }: { onClick: () => void; children: ReactNode; id?: string }) {
  return (
    <button id={id} type="button" onClick={onClick} className="mt-3 min-h-8 text-[13px] text-ok hover:underline">
      {children}
    </button>
  );
}

function RemoveButton({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button type="button" aria-label={label} onClick={onClick} className="inline-grid size-8 place-items-center text-dim hover:text-fail">
      ×
    </button>
  );
}

const formatSize = (n: number) => (n < 1024 ? `${n} B` : n < 1024 * 1024 ? `${(n / 1024).toFixed(1)} KB` : `${(n / 1024 / 1024).toFixed(1)} MB`);

function UploadIcon() {
  return (
    <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="square">
      <path d="M12 15V4M7.5 8.5 12 4l4.5 4.5" />
      <path d="M4 14v6h16v-6" />
    </svg>
  );
}

function CameraIcon() {
  return (
    <svg aria-hidden="true" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="square">
      <path d="M3 8h4l2-3h6l2 3h4v11H3z" />
      <circle cx="12" cy="13" r="3.5" />
    </svg>
  );
}

type Preview = { name: string; url: string | null };

// MediaPreviews shows a thumbnail of each picked image (a local blob: URL,
// made and revoked by BomImport, never uploaded) and a labelled box for each
// PDF.
function MediaPreviews({ previews }: { previews: Preview[] }) {
  return (
    <ul aria-label="Files to read" className="flex flex-wrap gap-3">
      {previews.map((f, i) => (
        <li key={`${f.name}-${i}`} className="flex w-[104px] flex-col gap-1 text-[11.5px] text-dim">
          <span className="grid size-[104px] place-items-center overflow-hidden border border-line bg-white">
            {f.url ? (
              // A local blob: URL; next/image cannot optimise it.
              // eslint-disable-next-line @next/next/no-img-element
              <img src={f.url} alt={`Preview of ${f.name}`} className="size-full object-contain" />
            ) : (
              <span aria-hidden="true" className="font-mono text-xs text-ink">
                PDF
              </span>
            )}
          </span>
          <span className="truncate" title={f.name}>
            {f.name}
          </span>
        </li>
      ))}
    </ul>
  );
}

function StatusBadge({ required }: { required: boolean }) {
  return (
    <span
      className={cx(
        "inline-flex items-center rounded-[2px] border px-2 py-0.5 text-[11px] font-medium whitespace-nowrap",
        required ? "border-ink bg-ink text-paper" : "border-line bg-paper text-dim",
      )}
    >
      {required ? "Required" : "Optional"}
    </span>
  );
}

// The heat-gun sample in every format the importer takes.
const SAMPLES = [
  { file: "heatgun-bom.csv", type: "text/csv", label: "CSV", note: "" },
  { file: "heatgun-bom.xlsx", type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", label: "Excel", note: "" },
  { file: "heatgun-bom.pdf", type: "application/pdf", label: "PDF", note: "" },
  { file: "heatgun-bom-photo.png", type: "image/png", label: copy.product.bomSamplePhoto, note: copy.product.bomSamplePhotoNote },
];

function DownloadIcon() {
  return (
    <svg aria-hidden="true" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="square">
      <path d="M12 4v11M7.5 10.5 12 15l4.5-4.5" />
      <path d="M4 14v6h16v-6" />
    </svg>
  );
}

// shrink re-encodes a large photo as a JPEG at most SCALE_TO px on its
// longest side (lib/media-upload), so a phone photo fits the 8 MB limit and
// uploads quickly. Anything else, or a browser that cannot decode the image,
// sends the file as it is; the server checks it either way.
async function shrink(f: File): Promise<File> {
  if (!isImage(f) || typeof createImageBitmap !== "function") return f;
  try {
    const bmp = await createImageBitmap(f);
    const size = scaledSize(bmp.width, bmp.height, f.size);
    if (!size) {
      bmp.close();
      return f;
    }
    const canvas = document.createElement("canvas");
    canvas.width = size.width;
    canvas.height = size.height;
    canvas.getContext("2d")?.drawImage(bmp, 0, 0, size.width, size.height);
    bmp.close();
    const blob = await new Promise<Blob | null>((ok) => canvas.toBlob(ok, "image/jpeg", 0.9));
    return blob ? new File([blob], f.name.replace(/\.[^.]+$/, "") + ".jpg", { type: "image/jpeg" }) : f;
  } catch {
    return f;
  }
}

function BomImport({
  name,
  family,
  draftFamily,
  imported,
  onImported,
  onDrafted,
  onEdit,
  onUseText,
  onPicked,
  onFailed,
}: {
  name: string;
  family: string;
  // The family an image or scan is read against (as for pasted text).
  draftFamily: string;
  onPicked?: (nameGuess: string) => void;
  onFailed?: () => void;
  imported: ImportResponse | null;
  onImported: (r: ImportResponse) => void;
  onDrafted: (r: ExtractMediaResponse) => void;
  onEdit: () => void;
  onUseText: (text: string) => void;
}) {
  const [files, setFiles] = useState<File[]>([]);
  const [busy, setBusy] = useState<"import" | "read" | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [pdfText, setPdfText] = useState<string | null>(null);
  const [drag, setDrag] = useState(false);
  const [previews, setPreviews] = useState<Preview[]>([]);
  // The blob: URLs alive now, revoked when replaced or on unmount.
  const urls = useRef<string[]>([]);
  useEffect(
    () => () => {
      urls.current.forEach((u) => URL.revokeObjectURL(u));
    },
    [],
  );
  const inputId = useId();
  const cameraId = useId();
  const file = files[0] ?? null;
  // Only the latest chosen file owns the import (#346). Every upload takes the
  // next number; each await below checks it is still the newest before it
  // touches the parent (onImported / onDrafted / onFailed) or this box (busy,
  // error, PDF text). Leaving the Import tab, a new case or navigation
  // unmounts the box, which also retires the pending upload.
  const latest = useRef(0);
  useEffect(
    () => () => {
      latest.current++;
    },
    [],
  );

  const upload = async (picked: File[]) => {
    const routed = routeFor(picked);
    if ("error" in routed) {
      setError(new Error(routed.error));
      return;
    }
    const f = picked[0];
    const mine = ++latest.current;
    const isLatest = () => latest.current === mine;
    // The typed name, else the file or the AI names it; the file's name is
    // only the last resort (18 Oct).
    const productName = name.trim();
    const fallbackName = f.name.replace(/\.[^.]+$/, "").replace(/[-_]+/g, " ");
    const hint = routed.route === "media" ? "" : nameFromFile(f.name);
    onPicked?.(hint);
    setFiles(picked);
    urls.current.forEach((u) => URL.revokeObjectURL(u));
    const shown = routed.route === "bom" ? [] : picked.map((x) => ({ name: x.name, url: isImage(x) ? URL.createObjectURL(x) : null }));
    urls.current = shown.flatMap((x) => (x.url ? [x.url] : []));
    setPreviews(shown);
    setBusy(routed.route === "media" ? "read" : "import");
    setError(null);
    setPdfText(null);
    try {
      if (routed.route === "bom") {
        const form = new FormData();
        form.append("file", f);
        if (productName) form.append("name", productName);
        form.append("fallback_name", fallbackName);
        if (hint) form.append("name_hint", hint);
        if (family) form.append("family", family);
        const r = await api.importBom(form);
        if (isLatest()) onImported(r);
        return;
      }
      if (routed.route === "pdf") {
        // A PDF with a table is read in the browser and imported as CSV; a
        // scan (no table) is read by the model instead.
        try {
          const { csv } = await pdfToBomCsv(f);
          // A newer file was chosen while the table was read: do not send this one.
          if (!isLatest()) return;
          const r = await api.importCsv({ csv, name: productName || undefined, fallback_name: fallbackName, name_hint: hint || undefined, family: family || undefined });
          if (isLatest()) onImported(r);
          return;
        } catch (e) {
          if (!(e instanceof PdfTableError)) throw e;
          if (!isLatest()) return;
          setPdfText(e.text);
          setBusy("read");
        }
      }
      const ready = await Promise.all(picked.map(shrink));
      if (!isLatest()) return;
      const big = tooLarge(ready);
      if (big) throw new Error(big);
      const form = new FormData();
      for (const x of ready) form.append("file", x, x.name);
      if (productName) form.append("name", productName);
      if (draftFamily) form.append("family", draftFamily);
      const r = await api.extractMedia(form);
      if (isLatest()) onDrafted(r);
    } catch (e) {
      if (!isLatest()) return;
      setError(e);
      onFailed?.();
    } finally {
      if (isLatest()) setBusy(null);
    }
  };

  // A sample loads straight into the importer, as if it were dropped here
  // (judge panel, 21 Nov: no download-then-drop).
  const loadSample = async (name: string, type: string) => {
    try {
      const r = await fetch(`/samples/${name}`);
      if (!r.ok) throw new Error(`Couldn't load the sample (${r.status}).`);
      await upload([new File([await r.blob()], name, { type })]);
    } catch (e) {
      setError(e);
    }
  };

  const pick = (list: FileList | null | undefined) => {
    const picked = Array.from(list ?? []);
    if (picked.length) void upload(picked);
  };

  const p = imported?.product;
  const groups = new Set([...(p?.components ?? []), ...(p?.operations ?? [])].map((x) => x.group).filter(Boolean));

  return (
    <div className="flex flex-col gap-5">
      <label
        htmlFor={inputId}
        onDragOver={(e) => {
          e.preventDefault();
          setDrag(true);
        }}
        onDragLeave={(e) => {
          // Moving over a child fires dragleave on the label too.
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDrag(false);
        }}
        onDrop={(e) => {
          e.preventDefault();
          setDrag(false);
          pick(e.dataTransfer.files);
        }}
        className={cx(
          "group flex cursor-pointer flex-col items-center gap-3 border-[1.5px] px-6 py-9 text-center transition-colors has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-ink",
          drag ? "border-solid border-ok bg-ok-wash" : "border-dashed border-guide bg-sheet hover:border-dim",
        )}
      >
        <span
          aria-hidden="true"
          className={cx(
            "grid size-12 place-items-center border bg-paper transition-transform",
            drag ? "-translate-y-1 border-ok text-ok" : "border-line text-ink group-hover:-translate-y-0.5",
          )}
        >
          <UploadIcon />
        </span>
        <span className="text-[15px] font-medium text-ink">
          {drag ? copy.product.bomDropActive : files.length > 1 ? `${files.length} files` : file ? file.name : copy.product.bomDrop}
        </span>
        <span className="duo text-xs text-dim">
          {file && !drag ? `${formatSize(files.reduce((n, x) => n + x.size, 0))} · ${copy.product.bomFormats}` : copy.product.bomFormats}
        </span>
        <span className="flex items-center gap-3 text-xs text-dim">
          <span className="h-px w-8 bg-line" />
          or
          <span className="h-px w-8 bg-line" />
        </span>
        <span className="inline-flex min-h-10 items-center justify-center gap-1.5 rounded-[2px] border border-ink bg-ink px-5 py-2 text-sm font-medium text-paper shadow-[3px_3px_0_var(--shadow)] group-hover:bg-body">
          {file ? copy.product.bomReplace : copy.product.bomBrowse}
        </span>
        <input
          id={inputId}
          type="file"
          multiple
          accept=".csv,.xlsx,.pdf,.png,.jpg,.jpeg,.webp,text/csv,application/pdf,image/png,image/jpeg,image/webp,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
          aria-describedby={`${inputId}-media`}
          className="sr-only"
          onChange={(e) => {
            pick(e.target.files);
            e.target.value = "";
          }}
        />
      </label>
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <p id={`${inputId}-media`} className="duo text-xs text-dim">
          {copy.product.bomMediaHelp}
        </p>
        {/* Phones: open the camera straight away. A label, so it is a real control for keyboards and screen readers. */}
        <label
          htmlFor={cameraId}
          className="inline-flex min-h-11 cursor-pointer items-center justify-center gap-1.5 self-start rounded-[2px] border border-ink bg-paper px-4 text-sm font-medium text-ink has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-ink hover:bg-wash sm:hidden"
        >
          <CameraIcon />
          {copy.product.bomPhoto}
          <input
            id={cameraId}
            type="file"
            accept="image/*"
            capture="environment"
            className="sr-only"
            onChange={(e) => {
              pick(e.target.files);
              e.target.value = "";
            }}
          />
        </label>
      </div>
      {previews.length > 0 && <MediaPreviews previews={previews} />}
      {busy === "import" && <Spinner label="Importing…" />}
      {busy === "read" && <Spinner label={copy.product.bomReading} />}
      {error ? <ErrorBox error={error} /> : null}
      {pdfText && pdfText.trim().length > 20 && (
        <p className="duo text-[13px]">
          No parts table found, so it was read as a scan. The PDF also has text.{" "}
          <button type="button" className="text-ok underline underline-offset-2" onClick={() => onUseText(pdfText)}>
            Use its text as the description
          </button>
        </p>
      )}
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 text-xs text-dim">
        <p>
          {copy.product.bomSamples}{" "}
          {SAMPLES.map((x, i) => (
            <span key={x.file}>
              {i > 0 ? " · " : null}
              <button
                type="button"
                className="inline-flex min-h-6 items-center text-ok underline underline-offset-2 disabled:text-dim"
                disabled={busy !== null}
                title={x.note}
                onClick={() => void loadSample(x.file, x.type)}
              >
                {x.label}
              </button>
              {x.note ? <span className="sr-only"> ({x.note})</span> : null}
            </span>
          ))}
          <span className="block">
            <a className="inline-flex items-center text-dim underline underline-offset-2" href="/samples/heatgun-bom.csv" download>
              {copy.product.bomSamplesDownload}
            </a>
          </span>
        </p>
        <a className="inline-flex items-center gap-1.5 text-ok underline underline-offset-2" href="/samples/bom-template.csv" download>
          <DownloadIcon />
          {copy.product.bomTemplate}
        </a>
      </div>
      <details aria-labelledby={`${inputId}-cols`} className="group">
        <summary className="mb-2 flex min-h-6 cursor-pointer list-none items-center gap-2 [&::-webkit-details-marker]:hidden">
          <span aria-hidden="true" className="inline-block w-3 text-dim transition-transform group-open:rotate-90">
            ▸
          </span>
          <h3 id={`${inputId}-cols`} className="text-[11px] font-medium uppercase tracking-[.06em] text-dim">
            {copy.product.bomColumnsTitle}
          </h3>
        </summary>
        {/* A table from sm up; stacked rows on phones, where four columns would be too narrow. */}
        <table className="w-full border-collapse border border-line bg-sheet text-left text-[13px] max-sm:block">
          <thead className="max-sm:sr-only">
            <tr className="border-b border-line bg-wash text-[11px] uppercase tracking-[.06em] text-dim">
              <th scope="col" className="px-3 py-2 font-medium">Field</th>
              <th scope="col" className="px-3 py-2 font-medium">Status</th>
              <th scope="col" className="px-3 py-2 font-medium">Format</th>
              <th scope="col" className="px-3 py-2 font-medium">Example</th>
            </tr>
          </thead>
          <tbody className="max-sm:block">
            {copy.product.bomColumns.map((c) => (
              <tr key={c.field} className="border-b border-line last:border-b-0 max-sm:grid max-sm:grid-cols-[1fr_auto] max-sm:gap-x-3 max-sm:gap-y-1 max-sm:px-3 max-sm:py-2.5">
                <th scope="row" className="whitespace-nowrap px-3 py-2 font-medium text-ink max-sm:p-0">
                  <code>{c.field}</code>
                </th>
                <td className="px-3 py-2 max-sm:p-0 max-sm:text-right">
                  <StatusBadge required={c.required} />
                </td>
                <td className="duo px-3 py-2 text-body max-sm:col-span-2 max-sm:p-0">{c.format}</td>
                <td className="px-3 py-2 text-dim max-sm:col-span-2 max-sm:p-0">
                  <span className="sm:hidden">e.g. </span>
                  <code>{c.example}</code>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        <p className="duo mt-2 text-xs text-dim">{copy.product.bomColumnsNote}</p>
      </details>
      {imported && p && (
        <Panel>
          <PanelHead right="Ready for the plan search">Imported</PanelHead>
          <p className="text-sm">
            {p.components.length} components · {p.operations?.length ?? 0} operations · {p.plants?.length ?? 0} plants · {groups.size} groups
          </p>
          {imported.warnings.length > 0 && (
            <ul className="duo mt-3 flex flex-col gap-1 border-l-2 border-ask-line pl-3 text-[13px] text-ask">
              {imported.warnings.map((w) => (
                <li key={w}>{w}</li>
              ))}
            </ul>
          )}
          <div className="mt-4 grid gap-3 sm:grid-cols-2">
            {(p.plants ?? []).map((pl) => (
              <div key={pl.id} className="border border-line bg-white p-3 text-[13px]">
                <Country name={pl.country} /> <span className="text-dim">· {pl.name || pl.id}</span>
                <div className="mt-1 flex flex-wrap gap-1">
                  {(pl.capabilities ?? []).map((c) => (
                    <Chip key={c}>{c}</Chip>
                  ))}
                </div>
              </div>
            ))}
          </div>
          <button type="button" onClick={onEdit} className="mt-4 text-[13px] text-ok hover:underline">
            Edit in Parts and plants →
          </button>
        </Panel>
      )}
    </div>
  );
}
