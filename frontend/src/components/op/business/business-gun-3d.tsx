"use client";

// The heat gun as a real 3D model for the business story (chapters 1 and 3):
// a see-through housing with the parts inside, each labelled with where it is
// made. Drag to turn it (fine pointers only, so phones keep scrolling).
// Before: motor and fan, circuit board, switch and power cord from China;
// housing and final assembly in Thailand. After: every part in Thailand.
import { useEffect, useRef } from "react";

type Part = { k: string; label: string; anchor: [number, number, number]; offset: [number, number] };

const PARTS: Part[] = [
  { k: "motor", label: "Motor and fan", anchor: [-1.0, 0.34, 0], offset: [-30, -120] },
  { k: "pcb", label: "Circuit board", anchor: [-0.74, -0.7, 0.17], offset: [-50, 120] },
  { k: "switch", label: "Switch", anchor: [-0.28, -0.6, 0.1], offset: [150, 30] },
  { k: "cord", label: "Power cord", anchor: [-0.5, -2.45, 0.95], offset: [170, 10] },
  { k: "housing", label: "Housing", anchor: [0.7, 0.55, 0.1], offset: [60, -90] },
];

// apart: the main parts come out and go back on a loop (chapter 1).
// sway: the gun swings about 35 degrees each way (chapters 1 and 3).
// solo: show just that one part, turning all the way round (chapter 2 tiles).
export function BusinessGun3D({ after, showLabels = true, compact = false, apart = false, sway: swayOn = false, solo, onToggle }: { after: boolean; showLabels?: boolean; compact?: boolean; apart?: boolean; sway?: boolean; solo?: string; onToggle?: () => void }) {
  const toggleRef = useRef(onToggle);
  useEffect(() => {
    toggleRef.current = onToggle;
  }, [onToggle]);
  const stage = useRef<HTMLDivElement>(null);
  const lines = useRef<SVGSVGElement>(null);
  const labels = useRef<HTMLDivElement>(null);
  // The country can change without rebuilding the scene (chapter 3's switch).
  const afterRef = useRef(after);
  const applyRef = useRef<(a: boolean) => void>(() => {});

  useEffect(() => {
    const el = stage.current, svg = lines.current, lab = labels.current;
    if (!el || !svg || !lab) return;
    let stop = false, raf = 0;
    let cleanup = () => {};

    (async () => {
      const THREE = await import("three");
      const { OrbitControls } = await import("three/addons/controls/OrbitControls.js");
      const { RoundedBoxGeometry } = await import("three/addons/geometries/RoundedBoxGeometry.js");
      if (stop) return;
      const css = getComputedStyle(el);
      const v = (n: string) => css.getPropertyValue(n).trim();
      const dim = v("--dim") || "#47566f", fail = v("--fail") || "#a3201f", ok = v("--ok") || "#1d4fc4";
      const font = css.fontFamily;
      let isAfter = afterRef.current;
      const partCol = isAfter ? 0x4f7fe0 : 0xcf4a43, partCol2 = isAfter ? 0x2f5fc8 : 0xa8322c;

      const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true });
      renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));
      renderer.outputColorSpace = THREE.SRGBColorSpace;
      renderer.toneMapping = THREE.ACESFilmicToneMapping;
      renderer.domElement.className = "biz-gun3d-canvas";
      // A click (not a drag) on the gun calls onToggle, e.g. to switch origin.
      let down: [number, number] | null = null;
      renderer.domElement.addEventListener("pointerdown", (e) => { down = [e.clientX, e.clientY]; });
      renderer.domElement.addEventListener("pointerup", (e) => {
        if (down && Math.hypot(e.clientX - down[0], e.clientY - down[1]) < 5) toggleRef.current?.();
        down = null;
      });
      el.prepend(renderer.domElement);

      const scene = new THREE.Scene();
      const cam = new THREE.PerspectiveCamera(26, 1, 0.1, 100);
      cam.position.set(3.5, 2.1, 11.2);
      const ctl = new OrbitControls(cam, renderer.domElement);
      ctl.target.set(0.15, -0.55, 0);
      ctl.enableZoom = false;
      ctl.enablePan = false;
      ctl.enableDamping = true;
      ctl.minPolarAngle = 0;
      ctl.maxPolarAngle = Math.PI;

      scene.add(new THREE.HemisphereLight(0xffffff, 0xc9d6ea, 1.5));
      const key = new THREE.DirectionalLight(0xffffff, 2.4);
      key.position.set(1.2, 9, 2);
      scene.add(key);
      const rim = new THREE.DirectionalLight(0xdfe8ff, 1.0);
      rim.position.set(-5, 2, -4);
      scene.add(rim);

      const std = (color: number, o: object = {}) => new THREE.MeshStandardMaterial({ color, roughness: 0.5, metalness: 0.05, ...o });
      const gun = new THREE.Group();
      scene.add(gun);
      const groups: Record<string, InstanceType<typeof THREE.Group>> = {};
      for (const p of PARTS) { groups[p.k] = new THREE.Group(); gun.add(groups[p.k]); }
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      const add = (k: string, geo: any, mat: InstanceType<typeof THREE.Material>, shadow = true) => {
        const m = new THREE.Mesh(geo, mat);
        void shadow;
        groups[k].add(m);
        return m;
      };

      // Housing: see-through, outlined.
      const shell = new THREE.MeshPhysicalMaterial({ color: 0xdfe8fb, transparent: true, opacity: 0.2, roughness: 0.08, metalness: 0, depthWrite: false, side: THREE.DoubleSide });
      const prof: [number, number][] = [[0.001, -1.75], [0.4, -1.75], [0.5, -1.66], [0.56, -1.45], [0.56, 0.62], [0.5, 0.86], [0.35, 0.98], [0.33, 2.02], [0.3, 2.05], [0.001, 2.05]];
      const grip = new THREE.Shape();
      grip.moveTo(-1.0, -0.2); grip.lineTo(-1.28, -1.85); grip.lineTo(-0.62, -1.85); grip.lineTo(-0.36, -0.2); grip.closePath();
      for (const g of [
        new THREE.LatheGeometry(prof.map(([r, x]) => new THREE.Vector2(r, x)), 96).rotateZ(-Math.PI / 2),
        new THREE.ExtrudeGeometry(grip, { depth: 0.44, bevelEnabled: true, bevelThickness: 0.06, bevelSize: 0.06, bevelSegments: 4, curveSegments: 12 }).translate(0, 0, -0.22),
        new RoundedBoxGeometry(1.0, 0.16, 0.78, 4, 0.06).translate(-0.95, -1.93, 0),
      ]) {
        add("housing", g, shell, false);
        groups.housing.add(new THREE.LineSegments(new THREE.EdgesGeometry(g, 28), new THREE.LineBasicMaterial({ color: 0x1d4fc4, transparent: true, opacity: 0.55 })));
      }
      for (let i = 0; i < 4; i++) add("housing", new THREE.TorusGeometry(0.545, 0.012, 8, 96).rotateY(Math.PI / 2).translate(-1.6 + i * 0.07, 0, 0), std(0x9fb4d8));

      // Rating plate.
      const cv = document.createElement("canvas");
      cv.width = 1024; cv.height = 368;
      const x = cv.getContext("2d");
      const drawPlate = () => {
        if (!x) return;
        const plate = isAfter ? ok : fail;
        x.fillStyle = "#ffffff"; x.fillRect(0, 0, 1024, 368);
        x.strokeStyle = plate; x.lineWidth = 12; x.strokeRect(6, 6, 1012, 356);
        x.fillStyle = dim; x.font = `500 52px ${font}`; x.fillText("HEAT GUN · 12.5 A · 120 V", 48, 96);
        x.fillStyle = plate; x.font = `600 ${isAfter ? 92 : 110}px ${font}`; x.fillText(isAfter ? "MADE IN THAILAND" : "MADE IN CHINA", 44, 236);
        x.fillStyle = dim; x.font = `400 42px ${font}`; x.fillText("PUT TOGETHER IN THAILAND", 48, 318);
      };
      drawPlate();
      const tex = new THREE.CanvasTexture(cv);
      // Redraw once the page font has loaded, so the plate uses it.
      void document.fonts.ready.then(() => { drawPlate(); tex.needsUpdate = true; });
      tex.colorSpace = THREE.SRGBColorSpace;
      tex.anisotropy = 8;
      // The rating plate names the product's country, so a lone housing (a
      // part tile) leaves it off.
      const plateMesh = add("housing", new THREE.PlaneGeometry(1.3, 0.47), new THREE.MeshStandardMaterial({ map: tex, roughness: 0.35 }), false);
      plateMesh.position.set(-0.3, 0.06, 0.585);
      plateMesh.visible = !solo;

      // Parts inside.
      const part = std(partCol), part2 = std(partCol2, { roughness: 0.4 });
      add("motor", new THREE.CylinderGeometry(0.34, 0.34, 0.55, 64).rotateZ(Math.PI / 2).translate(-1.0, 0, 0), part);
      add("motor", new THREE.CylinderGeometry(0.06, 0.06, 0.4, 16).rotateZ(Math.PI / 2).translate(-1.4, 0, 0), part2);
      add("motor", new THREE.CylinderGeometry(0.1, 0.1, 0.12, 32).rotateZ(Math.PI / 2).translate(-1.48, 0, 0), part2);
      for (let i = 0; i < 9; i++) add("motor", new THREE.BoxGeometry(0.025, 0.3, 0.13).translate(0, 0.2, 0).rotateY(0.5).rotateX((i / 9) * Math.PI * 2).translate(-1.48, 0, 0), part);
      add("pcb", new THREE.BoxGeometry(0.05, 0.78, 0.34).rotateZ(-0.17).translate(-0.76, -0.78, 0), part);
      for (const [y, h] of [[-0.5, 0.14], [-0.75, 0.22], [-1.02, 0.12]]) add("pcb", new THREE.BoxGeometry(0.09, h, 0.16).rotateZ(-0.17).translate(-0.7 + (y + 0.78) * 0.17, y, 0), part2);
      add("switch", new RoundedBoxGeometry(0.17, 0.36, 0.2, 3, 0.05).rotateZ(-0.17).translate(-0.33, -0.62, 0), part);
      const cord = new THREE.CatmullRomCurve3(([[-1.45, -1.93, 0], [-1.75, -2.05, 0], [-1.8, -2.4, 0.35], [-1.1, -2.45, 0.85], [-0.2, -2.45, 0.9], [0.3, -2.43, 0.62]] as const).map((p) => new THREE.Vector3(...p)));
      add("cord", new THREE.TubeGeometry(cord, 200, 0.045, 12), part);
      add("cord", new THREE.CylinderGeometry(0.07, 0.1, 0.28, 24).rotateZ(Math.PI / 2).translate(-1.55, -1.93, 0), part2);
      add("cord", new RoundedBoxGeometry(0.32, 0.18, 0.24, 3, 0.04).translate(0.42, -2.41, 0.56), part2);

      // Labels: built once, moved every frame.
      const NS = "http://www.w3.org/2000/svg";
      const tags = (showLabels ? PARTS : []).map((p) => {
        const line = document.createElementNS(NS, "line");
        line.setAttribute("stroke-width", "1");
        const dot = document.createElementNS(NS, "circle");
        dot.setAttribute("r", "3.5");
        svg.append(line, dot);
        const box = document.createElement("div");
        box.className = "biz-gun3d-label";
        const name = document.createElement("b");
        name.textContent = p.label;
        const tag = document.createElement("span");
        const where = document.createElement("span");
        where.className = "where";
        box.append(name, tag, where);
        lab.append(box);
        return { p, line, dot, box, tag, where };
      });
      const apply = (a: boolean) => {
        isAfter = a;
        part.color.setHex(a ? 0x4f7fe0 : 0xcf4a43);
        part2.color.setHex(a ? 0x2f5fc8 : 0xa8322c);
        drawPlate();
        tex.needsUpdate = true;
        for (const t of tags) {
          const th = a || t.p.k === "housing";
          const col = th ? ok : fail;
          t.line.setAttribute("stroke", col);
          t.dot.setAttribute("fill", col);
          t.tag.className = `biz-tag ${th ? "th" : "cn"}`;
          t.tag.textContent = th ? "TH" : "CN";
          t.tag.setAttribute("role", "img");
          t.tag.setAttribute("aria-label", th ? "Thailand" : "China");
          t.where.textContent = th ? "Made in Thailand" : "Made in China";
        }
      };
      apply(isAfter);
      applyRef.current = apply;

      const vec = new THREE.Vector3();
      let cw = 0, ch = 0;
      // The panel glide, run here (not in CSS) so the canvas and its labels
      // move in the same frame: same 600 ms curve as the panel.
      let glide: { dx: number; dy: number; s: number; ol: number; or: number; t0: number } | null = null;
      let gx = 0, gy = 0, gs = 1, bl = 0, br = 0;
      const bez = (t: number) => {
        // cubic-bezier(0.65, 0, 0.35, 1)
        let u = t;
        for (let i = 0; i < 6; i++) {
          const x = 3 * (1 - u) * (1 - u) * u * 0.65 + 3 * (1 - u) * u * u * 0.35 + u * u * u;
          const dxu = 3 * (1 - u) * (1 - u) * 0.65 + 6 * (1 - u) * u * (0.35 - 0.65) + 3 * u * u * (1 - 0.35);
          if (Math.abs(dxu) < 1e-6) break;
          u -= (x - t) / dxu;
          u = Math.min(1, Math.max(0, u));
        }
        return 3 * (1 - u) * u * u + u * u * u;
      };
      const stepGlide = (p: number) => {
        if (!glide) return;
        const e = window.matchMedia("(prefers-reduced-motion: reduce)").matches ? 1 : bez(Math.min(1, p));
        gx = glide.dx * (1 - e); gy = glide.dy * (1 - e); gs = glide.s + (1 - glide.s) * e; bl = glide.ol * (1 - e); br = glide.or * (1 - e);
        renderer.domElement.style.transform = `translate(-50%, -50%) translate(${gx}px, ${gy}px) scale(${gs})`;
        if (p >= 1) { glide = null; gx = gy = bl = br = 0; gs = 1; renderer.domElement.style.transform = ""; }
      };
      // Each label floats next to its part, as before, and follows it as the
      // gun turns. Every frame the labels are pushed apart so no two touch
      // and no label sits on another part's line. They keep last frame's
      // spot as the start, so they glide instead of jumping.
      const at: Record<string, [number, number]> = {};
      const size: Record<string, [number, number]> = {};
      const place = () => {
        const w = el.clientWidth, h = el.clientHeight;
        // Anchor the labels to where the gun is drawn right now (the canvas may
        // be mid-glide, moved and scaled); the labels themselves never scale.
        const vw = cw * gs, vh = ch * gs, ox = (w - vw) / 2 + gx, oy = (h - vh) / 2 + gy;
        const L = tags.map((t) => {
          vec.set(...t.p.anchor).add(groups[t.p.k].position).project(cam);
          const sx = ox + ((vec.x + 1) / 2) * vw, sy = oy + ((1 - vec.y) / 2) * vh;
          const left = t.p.offset[0] < 0;
          const sz = size[t.p.k] ?? (size[t.p.k] = [t.box.offsetWidth || 150, t.box.offsetHeight || 46]);
          const want: [number, number] = [sx + t.p.offset[0], sy + t.p.offset[1]];
          const cur = at[t.p.k];
          const k = !cur || glide ? 1 : 0.25;
          const pos: [number, number] = cur ? [cur[0] + (want[0] - cur[0]) * k, cur[1] + (want[1] - cur[1]) * k] : want;
          return { t, sx, sy, left, w: sz[0], h: sz[1], pos };
        });
        // The box of a label: x is its inner edge (right edge when it hangs left).
        const box = (q: (typeof L)[number], m: number) => {
          const x0 = q.left ? q.pos[0] - q.w : q.pos[0];
          return [x0 - m, q.pos[1] - q.h / 2 - m, x0 + q.w + m, q.pos[1] + q.h / 2 + m];
        };
        const clamp = (q: (typeof L)[number]) => {
          const lo = (q.left ? q.w + 8 : 8) + bl, hi = w - (q.left ? 8 : q.w + 8) + br;
          q.pos[0] = Math.max(lo, Math.min(q.pos[0], hi));
          q.pos[1] = Math.max(q.h / 2 + 8, Math.min(q.pos[1], h - q.h / 2 - 8));
        };
        // Push every pair of labels that touch apart, along the shorter overlap.
        const apart = () => {
          let any = false;
          for (let i = 0; i < L.length; i++) for (let j = i + 1; j < L.length; j++) {
            const a = box(L[i], 5), b = box(L[j], 5);
            const ox2 = Math.min(a[2], b[2]) - Math.max(a[0], b[0]), oy2 = Math.min(a[3], b[3]) - Math.max(a[1], b[1]);
            if (ox2 <= 0 || oy2 <= 0) continue;
            any = true;
            // Push apart along the shorter overlap, half each.
            if (oy2 <= ox2) { const d = (oy2 / 2 + 0.5) * (L[i].pos[1] < L[j].pos[1] ? -1 : 1); L[i].pos[1] += d; L[j].pos[1] -= d; }
            else { const d = (ox2 / 2 + 0.5) * (box(L[i], 0)[0] < box(L[j], 0)[0] ? -1 : 1); L[i].pos[0] += d; L[j].pos[0] -= d; }
          }
          return any;
        };
        // Each label picks one of eight spots around its part: the first that
        // touches no label or line placed before it, keeping its current spot
        // while that stays clear, so labels don't hop about.
        // The gun only sways, so each part stays on its side and its label
        // keeps its own spot next to it, following it smoothly.
        for (const q of L) { q.pos = [q.sx + q.t.p.offset[0], q.sy + q.t.p.offset[1]]; clamp(q); }
        // Labels never touching is the hard rule: finish with only that.
        for (let it = 0; it < 40 && apart(); it++) for (const q of L) clamp(q);
        for (const q of L) {
          at[q.t.p.k] = [q.left ? q.pos[0] - q.w / 2 : q.pos[0] + q.w / 2, q.pos[1]];
          const [lx, ly] = q.pos;
          q.t.line.setAttribute("x1", `${q.sx}`); q.t.line.setAttribute("y1", `${q.sy}`);
          q.t.line.setAttribute("x2", `${lx}`); q.t.line.setAttribute("y2", `${ly}`);
          q.t.dot.setAttribute("cx", `${q.sx}`); q.t.dot.setAttribute("cy", `${q.sy}`);
          q.t.box.style.opacity = "";
          q.t.line.style.opacity = "";
          q.t.box.style.transform = `translate(${lx}px, ${ly}px) ${q.left ? "translate(-100%, -50%)" : "translate(0, -50%)"}`;
        }
      };
      // Fit the camera so the whole gun stays inside the box from any angle:
      // a sphere around the gun's real shape.
      const pts: InstanceType<typeof THREE.Vector3>[] = [];
      const ptKey: string[] = [];
      const keyOf = (o: { parent: unknown }) => {
        let x = o as { parent: unknown } | null;
        while (x) { const k = PARTS.find((q) => groups[q.k] === x)?.k; if (k) return k; x = x.parent as { parent: unknown } | null; }
        return "housing";
      };
      if (solo) for (const q of PARTS) groups[q.k].visible = q.k === solo;
      gun.updateMatrixWorld(true);
      gun.traverse((o) => {
        const pos = (o as unknown as { geometry?: { attributes?: { position?: { count: number; getX(i: number): number; getY(i: number): number; getZ(i: number): number } } } }).geometry?.attributes?.position;
        if (!pos) return;
        const step = Math.max(1, Math.floor(pos.count / 150));
        for (let i = 0; i < pos.count; i += step) {
          const p = new THREE.Vector3(pos.getX(i), pos.getY(i), pos.getZ(i)).applyMatrix4(o.matrixWorld);
          const k = keyOf(o);
          if (solo && k !== solo) continue;
          pts.push(p); ptKey.push(k);
        }
      });
      // Centre on the middle of the whole gun (cord included) so it sits in
      // the middle of the box; the radius covers every point.
      const mid = new THREE.Box3().setFromPoints(pts).getCenter(new THREE.Vector3());
      // Chapter 1 ("alive"): the main parts come out of the housing and go
      // back, on a loop. Each moves straight out from the middle of the gun.
      const EX: Record<string, InstanceType<typeof THREE.Vector3>> = {};
      for (const q of PARTS) EX[q.k] = q.k === "housing" ? new THREE.Vector3() : new THREE.Vector3(...q.anchor).sub(mid).setZ(0.6).normalize().multiplyScalar(0.4);
      // Frame the gun so it also fits taken apart: no part leaves the box.
      if (apart) { const n0 = pts.length; for (let i = 0; i < n0; i++) if (ptKey[i] !== "housing") pts.push(pts[i].clone().add(EX[ptKey[i]])); }
      const sphere = new THREE.Sphere(mid, Math.max(...pts.map((q) => q.distanceTo(mid))));
      sphere.radius *= 1.02;
      ctl.target.copy(sphere.center);
      // Fit for the angle being viewed: the closest distance at which every
      // point of the gun is inside the frame. Recomputed as it turns, so it
      // fills the box at rest and is never cut off from any angle.
      const off = pts.map((q) => q.clone().sub(ctl.target));
      const d = new THREE.Vector3(), right = new THREE.Vector3(), up = new THREE.Vector3();
      const need = () => {
        const tv = Math.tan(THREE.MathUtils.degToRad(cam.fov) / 2) * (solo ? 0.72 : 0.9), th = tv * cam.aspect;
        d.copy(cam.position).sub(ctl.target).normalize();
        right.crossVectors(cam.up, d).normalize();
        up.crossVectors(d, right);
        let dist = 0;
        for (const q of off) {
          const z = q.dot(d);
          dist = Math.max(dist, z + Math.abs(q.dot(right)) / th, z + Math.abs(q.dot(up)) / tv);
        }
        return dist;
      };
      const setDist = (dist: number) => {
        d.copy(cam.position).sub(ctl.target).normalize();
        cam.position.copy(ctl.target).addScaledVector(d, dist);
        cam.near = Math.max(0.05, dist - sphere.radius * 2);
        cam.far = dist + sphere.radius * 2;
        cam.updateProjectionMatrix();
      };
      // The canvas keeps its size while its box changes (the side panel
      // sliding): it stays centred and just moves, with no resize and no
      // blank frame. It re-fits once the box has stopped changing.
      const resize = () => {
        const w = el.clientWidth, h = el.clientHeight;
        if (!w || !h) return;
        cw = w; ch = h;
        renderer.setSize(w, h, true);
        cam.aspect = w / h;
        cam.updateProjectionMatrix();
        setDist(need());
        renderer.render(scene, cam);
        place();
        el.dataset.ready = "1";
        // The side panel moved: start the gun where and as big as it was, then
        // let it grow or shrink into its new place on the panel's curve.
        if (snap) {
          // Where the gun will sit once the chapter's own glide is done, so the
          // start offset is right whether or not that glide is applied yet.
          const n = centre(), sc = snap.ppu / ppu();
          const chap = el.closest(".biz-ch") as HTMLElement | null, shell = el.closest(".biz-shell");
          const nowX = chap ? new DOMMatrixReadOnly(getComputedStyle(chap).transform === "none" ? undefined : getComputedStyle(chap).transform).m41 : 0;
          const sideW = window.innerWidth * 0.2;
          const startX = shell ? (shell.classList.contains("side-closed") ? sideW - 72 : 72 - sideW) : 0;
          const dx = snap.cx - (n.cx - nowX + startX), dy = snap.cy - n.cy;
          // The box's old edges, so the labels' edge limits glide too instead
          // of snapping to the new width.
          const er = el.getBoundingClientRect();
          const ol = snap.l - (er.left - nowX + startX), or = snap.r - (er.right - nowX + startX);
          snap = null;
          glide = { dx, dy, s: sc, ol, or, t0: performance.now() };
          stepGlide(0);
        }
      };
      let snap: { cx: number; cy: number; ppu: number; l: number; r: number } | null = null;
      const ppu = () => ch / (2 * cam.position.distanceTo(ctl.target) * Math.tan(THREE.MathUtils.degToRad(cam.fov) / 2));
      const centre = () => { const r = renderer.domElement.getBoundingClientRect(); return { cx: r.left + r.width / 2, cy: r.top + r.height / 2 }; };
      const before = () => { if (cw) { const r = el.getBoundingClientRect(); snap = { ...centre(), ppu: ppu(), l: r.left, r: r.right }; } };
      window.addEventListener("biz-before-layout", before);
      // Re-place at once when the panel moves, so no frame paints the old spot.
      const after = () => { if (snap) resize(); };
      window.addEventListener("biz-after-layout", after);
      const ro = new ResizeObserver(() => resize());
      ro.observe(el);
      resize();
      const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
      // Chapter 1 sways about 35 degrees each way instead of turning all the
      // way round, so parts never swap sides and their labels stay put. A
      // drag hands the gun to the visitor and the sway stops; a click does not.
      let sway = swayOn && !still;
      ctl.autoRotate = !!solo && !still;
      ctl.autoRotateSpeed = 3; // a part turns all the way round in about 20 s
      // Only draw while on screen.
      let onScreen = true;
      const io = new IntersectionObserver(([e]) => { onScreen = e.isIntersecting; });
      io.observe(el);
      const base = new THREE.Vector3();
      // Only a drag stops the sway; a click (which switches the gun) keeps it
      // swaying (30 Nov: two clicks used to leave it still).
      let press: [number, number] | null = null;
      el.addEventListener("pointerdown", (e) => { press = [e.clientX, e.clientY]; });
      el.addEventListener("pointermove", (e) => {
        if (press && Math.hypot(e.clientX - press[0], e.clientY - press[1]) >= 5) sway = false;
      });
      el.addEventListener("pointerup", () => { press = null; });
      const LOOP = 9000;
      const ease = (x: number) => (x <= 0 ? 0 : x >= 1 ? 1 : x < 0.5 ? 4 * x * x * x : 1 - Math.pow(-2 * x + 2, 3) / 2);
      const t0 = performance.now();
      const tick = () => {
        if (!onScreen) { raf = requestAnimationFrame(tick); return; }
        if (apart && !still) {
          // 0-30% together, 30-45% apart, 45-75% hold apart, 75-90% back, rest together
          const t = ((performance.now() - t0) % LOOP) / LOOP;
          const e = t < 0.6 ? ease((t - 0.3) / 0.15) : 1 - ease((t - 0.75) / 0.15);
          for (const q of PARTS) groups[q.k].position.copy(EX[q.k]).multiplyScalar(e);
        }
        if (sway) {
          if (!base.lengthSq()) base.copy(cam.position).sub(ctl.target);
          const a = THREE.MathUtils.degToRad(35) * Math.sin(((performance.now() - t0) / 12000) * Math.PI * 2);
          const len = cam.position.distanceTo(ctl.target);
          cam.position.copy(base).applyAxisAngle(cam.up, a).setLength(len).add(ctl.target);
        }
        ctl.update();
        const now = cam.position.distanceTo(ctl.target), want = need();
        // Zoom out at once when the gun needs room; ease in only when there is spare room.
        if (want > now) setDist(want);
        else if (now - want > 1e-3) setDist(now + (want - now) * 0.2);
        if (glide) stepGlide((performance.now() - glide.t0) / 600);
        renderer.render(scene, cam);
        place();
        raf = requestAnimationFrame(tick);
      };
      tick();

      cleanup = () => {
        cancelAnimationFrame(raf);
        window.removeEventListener("biz-before-layout", before);
        window.removeEventListener("biz-after-layout", after);
        ro.disconnect();
        io.disconnect();
        ctl.dispose();
        scene.traverse((o) => {
          const m = o as unknown as { geometry?: { dispose(): void }; material?: { dispose(): void } };
          m.geometry?.dispose();
          m.material?.dispose();
        });
        tex.dispose();
        renderer.dispose();
        renderer.domElement.remove();
        svg.replaceChildren();
        lab.replaceChildren();
      };
    })().catch((e) => console.error("[gun3d]", e));

    return () => {
      stop = true;
      cleanup();
    };
  }, [apart, swayOn, solo, showLabels]);

  useEffect(() => {
    afterRef.current = after;
    applyRef.current(after);
  }, [after]);

  return (
    <div
      ref={stage}
      className={`biz-gun3d${compact ? " compact" : ""}${solo ? " solo" : ""}${onToggle ? " clickable" : ""}`}
      role="img"
      aria-label={
        solo
          ? `3D ${PARTS.find((q) => q.k === solo)?.label.toLowerCase() ?? "part"}, turning`
          : after
          ? "3D heat gun. Every part is made in Thailand, and its rating plate reads Made in Thailand"
          : "3D heat gun. Motor and fan, circuit board, switch and power cord are made in China. The housing is made in Thailand, where it is put together. Its rating plate reads Made in China"
      }
    >
      <svg className="biz-gun3d-skel" viewBox="0 0 400 300" aria-hidden="true">
        <path d="M70 90h200l24 14h56v52h-56l-24 14h-60l-22 90h-62l22-90H70a20 20 0 0 1-20-20v-40a20 20 0 0 1 20-20z" />
      </svg>
      <svg ref={lines} className="biz-gun3d-lines" aria-hidden="true" />
      <div ref={labels} className="biz-gun3d-labs" aria-hidden="true" />
    </div>
  );
}
