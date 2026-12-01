import { AppBar, Main } from "@/components/op/chrome";
import { copy } from "@/lib/copy";
import "@/components/op/biz-skin.css";

type Doc = { title: string; intro: string; short: readonly string[]; sections: readonly { h: string; p: readonly string[] }[] };

const slug = (s: string) => s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");

// The privacy policy and terms (D80), one template for both (canvas
// "Every page, proposed" 17, 1 Dec): a contents list on the left, an
// "In short" box of four plain points, then the sections at reading width.
export function LegalPage({ doc }: { doc: Doc }) {
  const L = copy.legal;
  return (
    <div className="biz-skin">
      <AppBar active="none" />
      <Main className="grid gap-10 lg:grid-cols-[200px_minmax(0,720px)]">
        <nav aria-label="Contents" className="hidden lg:block">
          <ul className="sticky top-24 flex flex-col gap-0.5 text-sm">
            {[{ h: "In short" }, ...doc.sections, { h: "Contact" }].map((s) => (
              <li key={s.h}>
                <a href={`#${slug(s.h)}`} className="flex min-h-9 items-center rounded-lg px-3 text-dim hover:bg-wash hover:text-ink">
                  {s.h}
                </a>
              </li>
            ))}
          </ul>
        </nav>
        <article className="flex min-w-0 flex-col gap-8">
          <div className="flex flex-col gap-2.5">
            <p className="eyebrow">Last updated {L.updated}</p>
            <h1 className="text-[40px] font-medium leading-tight tracking-[-0.03em]">{doc.title}</h1>
            <p className="read text-lg leading-7 text-body">{doc.intro}</p>
          </div>
          <section id="in-short" aria-labelledby="in-short-h" className="biz-card flex flex-col gap-3 p-6">
            <h2 id="in-short-h" className="text-base font-semibold">
              In short
            </h2>
            <ul className="flex flex-col gap-2.5">
              {doc.short.map((t) => (
                <li key={t} className="flex gap-3 text-[15px] leading-[22px] text-body">
                  <span aria-hidden="true" className="mt-2 size-1.5 shrink-0 rounded-full bg-ok" />
                  {t}
                </li>
              ))}
            </ul>
          </section>
          {doc.sections.map((s) => (
            <section key={s.h} id={slug(s.h)} className="flex scroll-mt-24 flex-col gap-3">
              <h2 className="text-[22px] font-medium tracking-[-0.02em]">{s.h}</h2>
              {s.p.map((t) => (
                <p key={t} className="read text-base leading-relaxed text-body">
                  {t}
                </p>
              ))}
            </section>
          ))}
          <section id="contact" className="flex scroll-mt-24 flex-col gap-3">
            <h2 className="text-[22px] font-medium tracking-[-0.02em]">Contact</h2>
            <p className="read text-base text-body">
              Questions or requests:{" "}
              <a href={`mailto:${L.contact}`} className="text-ok underline underline-offset-2">
                {L.contact}
              </a>
            </p>
          </section>
        </article>
      </Main>
    </div>
  );
}
