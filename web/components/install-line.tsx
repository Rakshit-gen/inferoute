"use client";

import { useEffect, useRef, useState } from "react";
import { Owl } from "@/components/owl";

// Colour rules for the whole page: black is the path inferoute chose, violet is
// the cache, red is a refused attempt. Everything else stays graphite.

const reduced = () =>
  window.matchMedia("(prefers-reduced-motion: reduce)").matches;

/**
 * Progress 0..1 of a tall section scrolling past a sticky child. Below lg, or
 * with reduced motion, the section is not sticky and reads as finished (1).
 */
function useSeen<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const [seen, setSeen] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (reduced()) return setSeen(true);
    const io = new IntersectionObserver(
      ([e]) => e.isIntersecting && (setSeen(true), io.disconnect()),
      {
        threshold: 0.35,
      },
    );
    io.observe(el);
    return () => io.disconnect();
  }, []);
  return [ref, seen] as const;
}

/* ---------------------------------------------------------------- panel */

/** The one container on the page: graphite box, mono header bar, optional footer bar. */
export function Panel({
  title,
  meta,
  footer,
  flush,
  children,
}: {
  title: React.ReactNode;
  meta?: React.ReactNode;
  footer?: React.ReactNode;
  flush?: boolean;
  children: React.ReactNode;
}) {
  return (
    <div className="flex min-w-0 flex-col overflow-hidden rounded-md border border-line bg-panel">
      <div className="flex h-10 items-center justify-between gap-4 border-b border-line px-4 text-[13px] text-ink-dim">
        <span className="min-w-0 truncate text-ink">{title}</span>
        {meta && <span className="shrink-0">{meta}</span>}
      </div>
      <div className={`flex-1 ${flush ? "" : "p-4 sm:p-5"}`}>{children}</div>
      {footer && (
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-t border-line px-4 py-2.5 text-[13px] text-ink-dim">
          {footer}
        </div>
      )}
    </div>
  );
}

/** Copy a command, with a short confirmation. */
function useCopy() {
  const [copied, setCopied] = useState(false);
  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 1400);
    } catch {
      /* clipboard blocked: the text is still selectable */
    }
  };
  return [copied, copy, () => setCopied(false)] as const;
}

const INSTALL_ONE =
  "curl -fsSL https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/install.sh | sh";

/** The install one-liner as a single copyable row. */
export function InstallLine() {
  const [copied, copy] = useCopy();
  return (
    <button
      onClick={() => copy(INSTALL_ONE)}
      className="group flex w-full max-w-xl items-center gap-3 rounded-md border border-line bg-panel px-4 py-3 text-left font-mono text-[12.5px] transition-colors hover:border-ink-dim"
    >
      <span className="text-ink-dim">$</span>
      <span className="min-w-0 flex-1 truncate text-ink">{INSTALL_ONE}</span>
      <span className="shrink-0 text-[12px] text-ink-dim transition-colors group-hover:text-ink">
        {copied ? "copied" : "copy"}
      </span>
    </button>
  );
}

/* -------------------------------------------------------- hero diagram */

const CLIENTS = [
  { name: "OpenAI SDK", sub: "Python, Node" },
  { name: "LangChain", sub: "ChatOpenAI" },
  { name: "curl", sub: "any HTTP client" },
];
const SERVERS = [
  { name: "vllm-a", engine: "vLLM", model: "llama3:70b" },
  { name: "vllm-b", engine: "vLLM", model: "llama3:70b" },
  { name: "sglang-a", engine: "SGLang", model: "qwen2.5" },
  { name: "ollama", engine: "Ollama", model: "llama3:8b" },
];
const CHECKS = ["API key", "Rate limit", "Cache", "Route"] as const;

type Scene = {
  from: number;
  to: number | null; // null: answered from the cache
  down?: number; // a backend that refused first
  model: string;
  cache: "miss" | "hit";
  result: string;
};
// Each one is something inferoute actually does; nothing here is a measurement.
const SCENES: Scene[] = [
  {
    from: 0,
    to: 0,
    model: "llama3:70b",
    cache: "miss",
    result: "Answered by vllm-a",
  },
  {
    from: 1,
    to: 2,
    model: "qwen2.5",
    cache: "miss",
    result: "Answered by sglang-a",
  },
  {
    from: 2,
    to: null,
    model: "llama3:70b",
    cache: "hit",
    result: "Replayed from the cache",
  },
  {
    from: 0,
    to: 0,
    down: 1,
    model: "llama3:70b",
    cache: "miss",
    result: "vllm-b refused, retried on vllm-a",
  },
  {
    from: 1,
    to: 3,
    model: "llama3:8b",
    cache: "miss",
    result: "Answered by ollama",
  },
];

// 0 idle, 1 into the gateway, 2-5 checks, 6 out to a server, 7 done
const STEP_MS = [0, 650, 170, 170, 170, 170, 700, 1500];

type Pt = { x: number; y: number };
const curve = (a: Pt, b: Pt) => {
  const dx = Math.max(40, (b.x - a.x) * 0.55);
  return `M ${a.x} ${a.y} C ${a.x + dx} ${a.y}, ${b.x - dx} ${b.y}, ${b.x} ${b.y}`;
};

/**
 * What inferoute is, in one picture: your apps on the left, one endpoint in the
 * middle, your own servers on the right. It loops through a few real cases:
 * a normal request, a cache hit and a failover, lighting the checks each one passes.
 */
export function GatewayDiagram() {
  const box = useRef<HTMLDivElement>(null);
  const gate = useRef<HTMLDivElement>(null);
  const left = useRef<(HTMLDivElement | null)[]>([]);
  const right = useRef<(HTMLDivElement | null)[]>([]);
  const [paths, setPaths] = useState<{
    ins: string[];
    outs: string[];
    w: number;
    h: number;
  } | null>(null);
  const [scene, setScene] = useState(0);
  const [phase, setPhase] = useState(7);

  // Lines follow the real card positions, so they stay right at any width.
  useEffect(() => {
    const measure = () => {
      const root = box.current?.getBoundingClientRect();
      const g = gate.current?.getBoundingClientRect();
      if (!root || !g || root.width < 700) return setPaths(null);
      const rel = (r: DOMRect, side: "l" | "r"): Pt => ({
        x: (side === "l" ? r.left : r.right) - root.left,
        y: r.top + r.height / 2 - root.top,
      });
      const gy = g.top + g.height / 2 - root.top;
      const ins = left.current.map((el, i) =>
        curve(rel(el!.getBoundingClientRect(), "r"), {
          x: g.left - root.left,
          y: gy + (i - 1) * 14,
        }),
      );
      const outs = right.current.map((el, i) =>
        curve(
          { x: g.right - root.left, y: gy + (i - 1.5) * 12 },
          rel(el!.getBoundingClientRect(), "l"),
        ),
      );
      setPaths({ ins, outs, w: root.width, h: root.height });
    };
    measure();
    const ro = new ResizeObserver(measure);
    if (box.current) ro.observe(box.current);
    return () => ro.disconnect();
  }, []);

  useEffect(() => {
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const t = setTimeout(() => {
      if (phase < 7) return setPhase(phase + 1);
      setScene((s) => (s + 1) % SCENES.length);
      setPhase(1);
    }, STEP_MS[phase] || 400);
    return () => clearTimeout(t);
  }, [phase]);

  const sc = SCENES[scene];
  const checkState = (i: number) => {
    if (phase < 2 + i) return "idle";
    if (CHECKS[i] === "Cache") return sc.cache === "hit" ? "hit" : "pass";
    if (CHECKS[i] === "Route") return sc.to === null ? "skip" : "pass";
    return "pass";
  };
  const serverState = (i: number) => {
    if (i === sc.down && phase >= 6) return "down";
    if (i === sc.to && phase >= 7) return "on";
    return "idle";
  };

  return (
    <div className="overflow-hidden rounded-xl border border-line bg-panel">
      <div className="flex h-11 items-center justify-between border-b border-line px-5 text-[13px]">
        <span className="font-medium text-ink">How a request moves</span>
        <span className="hidden text-ink-dim sm:inline">
          OpenAI API in, OpenAI API out
        </span>
      </div>

      <div
        ref={box}
        className="gw-grid relative grid gap-6 p-5 md:grid-cols-[minmax(0,13rem)_minmax(0,1fr)_minmax(0,19rem)_minmax(0,1fr)_minmax(0,14rem)] md:items-center md:gap-0 md:px-8 md:py-10"
      >
        {paths && (
          <svg
            className="pointer-events-none absolute inset-0 hidden md:block"
            width={paths.w}
            height={paths.h}
            aria-hidden
          >
            {paths.ins.map((d, i) => {
              const live = i === sc.from && phase >= 1;
              return (
                <g key={`i${i}`}>
                  <path
                    d={d}
                    fill="none"
                    stroke="var(--line)"
                    strokeWidth="1.5"
                  />
                  {live && (
                    <path
                      key={`${scene}`}
                      d={d}
                      pathLength={100}
                      fill="none"
                      stroke="var(--route)"
                      strokeWidth="2"
                      strokeLinecap="round"
                      className="gw-beam"
                    />
                  )}
                </g>
              );
            })}
            {paths.outs.map((d, i) => {
              const refused = i === sc.down && phase >= 6;
              const live = i === sc.to && phase >= 6;
              return (
                <g key={`o${i}`}>
                  <path
                    d={d}
                    fill="none"
                    stroke={refused ? "var(--alert)" : "var(--line)"}
                    strokeWidth="1.5"
                    strokeDasharray={refused ? "4 5" : undefined}
                    className="transition-[stroke] duration-300"
                  />
                  {live && (
                    <path
                      key={`${scene}`}
                      d={d}
                      pathLength={100}
                      fill="none"
                      stroke="var(--route)"
                      strokeWidth="2"
                      strokeLinecap="round"
                      className={`gw-beam ${sc.down !== undefined ? "gw-beam-late" : ""}`}
                    />
                  )}
                </g>
              );
            })}
          </svg>
        )}

        <div className="relative md:col-start-1">
          <div className="mb-1 text-[12px] font-medium text-ink-dim">
            Your apps
          </div>
          <div className="grid grid-cols-3 gap-2 md:block md:space-y-2.5">
            {CLIENTS.map((c, i) => (
              <div
                key={c.name}
                ref={(el) => {
                  left.current[i] = el;
                }}
                className={`gw-node ${i === sc.from && phase >= 1 ? "gw-node-on" : ""}`}
              >
                <div className="text-[14px] font-medium text-ink">{c.name}</div>
                <div className="hidden text-[12px] text-ink-dim md:block">
                  {c.sub}
                </div>
              </div>
            ))}
          </div>
        </div>

        <div
          ref={gate}
          className="relative rounded-xl border border-ink/80 bg-void shadow-[0_1px_0_rgb(0_0_0/0.04),0_12px_32px_-12px_rgb(0_0_0/0.25)] md:col-start-3"
        >
          <div className="flex items-center gap-2.5 border-b border-line px-4 py-3">
            <Owl className="h-7 w-7" />
            <div className="min-w-0">
              <div className="text-[15px] font-semibold leading-tight text-ink">
                inferoute
              </div>
              <div className="font-mono text-[11.5px] text-ink-dim">
                POST /v1/chat/completions
              </div>
            </div>
          </div>
          <ul className="space-y-1 px-3 py-3">
            {CHECKS.map((c, i) => {
              const st = checkState(i);
              const note =
                st === "idle"
                  ? ""
                  : c === "Cache"
                    ? st === "hit"
                      ? "hit"
                      : "miss"
                    : c === "Route"
                      ? st === "skip"
                        ? "not needed"
                        : sc.model
                      : "ok";
              return (
                <li key={c} className={`gw-check gw-check-${st}`}>
                  <span className="gw-tick" aria-hidden>
                    <svg viewBox="0 0 12 12" className="h-2.5 w-2.5">
                      <path
                        d="M2.5 6.2 5 8.5l4.5-5"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="1.8"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                      />
                    </svg>
                  </span>
                  <span className="text-ink">{c}</span>
                  <span className="ml-auto truncate font-mono text-[11.5px]">
                    {note}
                  </span>
                </li>
              );
            })}
          </ul>
          <div
            className="flex h-10 items-center gap-2 border-t border-line px-4 text-[12.5px]"
            aria-live="polite"
          >
            <span
              className={`h-1.5 w-1.5 shrink-0 rounded-full transition-colors ${phase >= 7 ? (sc.down !== undefined ? "bg-warn" : "bg-ok") : "bg-line"}`}
            />
            <span
              className={`truncate transition-opacity duration-300 ${phase >= 7 ? "text-ink opacity-100" : "opacity-0"}`}
            >
              {sc.result}
            </span>
          </div>
        </div>

        <div className="relative md:col-start-5">
          <div className="mb-1 text-[12px] font-medium text-ink-dim">
            Your servers
          </div>
          <div className="grid grid-cols-2 gap-2 md:block md:space-y-2.5">
            {SERVERS.map((s, i) => {
              const st = serverState(i);
              return (
                <div
                  key={s.name}
                  ref={(el) => {
                    right.current[i] = el;
                  }}
                  className={`gw-node ${st === "on" ? "gw-node-on" : ""} ${st === "down" ? "gw-node-down" : ""}`}
                >
                  <div className="flex items-center gap-2">
                    <span
                      className={`h-1.5 w-1.5 rounded-full transition-colors ${st === "down" ? "bg-alert" : "bg-ok"}`}
                    />
                    <span className="text-[14px] font-medium text-ink">
                      {s.name}
                    </span>
                    <span className="ml-auto text-[12px] text-ink-dim">
                      {s.engine}
                    </span>
                  </div>
                  <div className="mt-0.5 pl-3.5 font-mono text-[11.5px] text-ink-dim">
                    {s.model}
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
}

/* ------------------------------------------------------- prefix affinity */

const CONVS = 6;
const TURNS = 6;
// round_robin: a shared counter hands each turn to whoever is next, with other
// conversations interleaved. prefix_affinity: turn one goes wherever is free,
// every later turn follows its prefix back.
const rr = (c: number, t: number) => (c * 7 + t * 5 + (t % 3)) % 4;
const pa = (c: number) => (c * 3 + 1) % 4;

function TurnGrid({
  seen,
  pick,
}: {
  seen: boolean;
  pick: (c: number, t: number) => number;
}) {
  return (
    <div className="space-y-1.5">
      <div className="flex items-center gap-1.5 text-[12px] text-ink-dim">
        <span className="w-11 shrink-0" />
        {Array.from({ length: TURNS }, (_, t) => (
          <span key={t} className="flex-1 text-center">
            t{t + 1}
          </span>
        ))}
      </div>
      {Array.from({ length: CONVS }, (_, c) => (
        <div key={c} className="flex items-center gap-1.5">
          <span className="w-12 shrink-0 text-[12.5px] text-ink-dim">
            conv {c + 1}
          </span>
          {Array.from({ length: TURNS }, (_, t) => {
            const b = pick(c, t);
            const hit = t > 0 && pick(c, t - 1) === b;
            return (
              <span
                key={t}
                className={`grid h-6 flex-1 place-items-center rounded-[3px] border font-mono text-[11px] transition-colors duration-500 ${
                  seen && hit
                    ? "border-route bg-route text-void"
                    : "border-line text-ink-dim"
                }`}
                style={{ transitionDelay: `${(t * CONVS + c) * 18}ms` }}
              >
                {"abcd"[b]}
              </span>
            );
          })}
        </div>
      ))}
    </div>
  );
}

export function AffinityGrids() {
  const [ref, seen] = useSeen<HTMLDivElement>();
  return (
    <div ref={ref} className="space-y-3">
      <div className="grid gap-4 sm:grid-cols-2">
        <Panel
          title="round_robin"
          footer={
            <>
              <span>cache hit 71.5%</span>
              <span>p99 115 ms</span>
            </>
          }
        >
          <TurnGrid seen={seen} pick={rr} />
        </Panel>
        <Panel
          title="prefix_affinity"
          footer={
            <>
              <span className="text-route">cache hit 93.5%</span>
              <span className="text-route">p99 52.2 ms</span>
            </>
          }
        >
          <TurnGrid seen={seen} pick={(c) => pa(c)} />
        </Panel>
      </div>
      <p className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[13px] text-ink-dim">
        <span className="inline-flex items-center gap-2">
          <span className="h-3 w-3 rounded-[2px] bg-route" /> turn went back to
          the backend that has its prefix cached
        </span>
        <span>letters are backends a to d</span>
      </p>
    </div>
  );
}

/* ------------------------------------------------------------ install */

const INSTALL = [
  {
    tab: "Binary",
    code: `${INSTALL_ONE}
curl -O https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/config.example.json
inferouted -config config.example.json`,
    note: "Checks the release against checksums.txt, and its cosign signature if cosign is installed.",
  },
  {
    tab: "Docker",
    code: `docker run -p 8081:8081 \\
  -v $PWD/config.json:/etc/secrets/config.json \\
  ghcr.io/rakshit-gen/inferoute:0.4.0`,
    note: "Multi-arch, signed with cosign, SBOM and provenance attached.",
  },
  {
    tab: "Helm",
    code: `helm install gw deploy/helm/inferoute -f values.yaml`,
    note: "Config in a Secret, /readyz for readiness, a PodDisruptionBudget, optional alerts and a Grafana dashboard.",
  },
  {
    tab: "No GPU",
    code: `git clone https://github.com/Rakshit-gen/inferoute && cd inferoute
./scripts/local-stack.sh`,
    note: "The gateway in front of two mock backends that echo prompts back, streaming included, on :8091.",
  },
];

export function InstallTabs() {
  const [i, setI] = useState(0);
  const [copied, copy, reset] = useCopy();
  const cur = INSTALL[i];
  return (
    <Panel
      flush
      title={
        <span role="tablist" className="-ml-4 flex">
          {INSTALL.map((t, k) => (
            <button
              key={t.tab}
              role="tab"
              aria-selected={k === i}
              onClick={() => (setI(k), reset())}
              className={`relative h-10 px-4 transition-colors ${k === i ? "text-ink" : "text-ink-dim hover:text-ink"}`}
            >
              {t.tab}
              <span
                className={`absolute inset-x-3 -bottom-px h-px bg-route transition-transform duration-300 ${k === i ? "scale-x-100" : "scale-x-0"}`}
              />
            </button>
          ))}
        </span>
      }
      meta={
        <button
          onClick={() => copy(cur.code)}
          className="transition-colors hover:text-ink"
        >
          {copied ? "copied" : "copy"}
        </button>
      }
      footer={<span>{cur.note}</span>}
    >
      <Steps key={i} code={cur.code} />
    </Panel>
  );
}

// The commands, numbered, with the one to run next lit. Steps every 1.8 s while on screen.
function Steps({ code }: { code: string }) {
  const lines = code.split("\n");
  const ref = useRef<HTMLPreElement>(null);
  const [at, setAt] = useState(0);
  useEffect(() => {
    if (
      matchMedia("(prefers-reduced-motion: reduce)").matches ||
      lines.length < 2
    )
      return;
    let id = 0;
    const io = new IntersectionObserver(([e]) => {
      clearInterval(id);
      if (e.isIntersecting)
        id = window.setInterval(
          () => setAt((a) => (a + 1) % lines.length),
          1800,
        );
    });
    if (ref.current) io.observe(ref.current);
    return () => (io.disconnect(), clearInterval(id));
  }, [lines.length]);
  return (
    <pre
      ref={ref}
      className="tab-in overflow-x-auto py-3 font-mono text-[12.5px] leading-relaxed text-ink-dim sm:py-4"
    >
      {lines.map((l, k) => (
        <div
          key={k}
          data-on={k === at}
          className="step-line flex gap-4 px-4 py-1 sm:px-5"
        >
          <span className="w-4 shrink-0 select-none text-right opacity-50">
            {k + 1}
          </span>
          <span className="whitespace-pre">{l}</span>
        </div>
      ))}
    </pre>
  );
}

/* ------------------------------------------------- benchmarks, sketched */

// Seeded so the server and the browser draw the same wobble.
function rng(seed: number) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// A pen line: a slight bow in the middle and ends that miss by a pixel.
function pen(r: () => number, x1: number, y1: number, x2: number, y2: number) {
  const j = () => (r() - 0.5) * 2;
  const len = Math.hypot(x2 - x1, y2 - y1);
  const bow = Math.min(3, len * 0.015);
  const nx = -(y2 - y1) / (len || 1);
  const ny = (x2 - x1) / (len || 1);
  const cx = (x1 + x2) / 2 + nx * bow * j();
  const cy = (y1 + y2) / 2 + ny * bow * j();
  return `M ${x1 + j()} ${y1 + j()} Q ${cx} ${cy} ${x2 + j()} ${y2 + j()}`;
}

function penBox(r: () => number, x: number, y: number, w: number, h: number) {
  return [
    pen(r, x, y, x + w, y),
    pen(r, x + w, y, x + w, y + h),
    pen(r, x + w, y + h, x, y + h),
    pen(r, x, y + h, x, y),
  ].join(" ");
}

type SketchRow = { label: string; value: number; text: string; us?: boolean };

/** Horizontal bars drawn like a whiteboard sketch: hatched fill, double pen outline, hand-written values. */
function SketchBars({
  id,
  rows,
  max,
  note,
}: {
  id: string;
  rows: SketchRow[];
  max: number;
  note?: React.ReactNode;
}) {
  const [ref, seen] = useSeen<HTMLDivElement>();
  const W = 520;
  const LX = 150;
  const BW = 290;
  const RH = 38;
  const H = rows.length * RH + 16;
  const r = rng(id.length * 9973 + rows.length);
  return (
    <div ref={ref}>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        className="h-auto w-full overflow-visible"
        role="img"
        aria-label={rows.map((x) => `${x.label} ${x.text}`).join(", ")}
      >
        <path
          d={pen(r, LX, 4, LX, H - 4)}
          fill="none"
          stroke="var(--ink-dim)"
          strokeWidth="1.2"
          strokeLinecap="round"
        />
        {rows.map((row, i) => {
          const y = 10 + i * RH;
          const w = Math.max(3, (row.value / max) * BW);
          const h = RH - 14;
          const ink = row.us ? "var(--ink)" : "var(--ink-dim)";
          const gap = row.us ? 4 : 6;
          const hatch = [];
          for (let k = -h; k < w; k += gap)
            hatch.push(pen(r, LX + k, y + h, LX + k + h, y));
          const delay = `${i * 160}ms`;
          return (
            <g key={row.label}>
              <text
                x={LX - 12}
                y={y + h / 2 + 4}
                textAnchor="end"
                fontSize="12.5"
                fill={row.us ? "var(--ink)" : "var(--ink-dim)"}
                style={{ fontFamily: "var(--font-sans), sans-serif" }}
              >
                {row.label}
              </text>
              <clipPath id={`${id}-c${i}`}>
                <rect
                  x={LX}
                  y={y}
                  height={h}
                  width={seen ? w : 0}
                  style={{
                    transition: `width 900ms cubic-bezier(.2,.8,.2,1) ${delay}`,
                  }}
                />
              </clipPath>
              <g clipPath={`url(#${id}-c${i})`}>
                <path
                  d={hatch.join(" ")}
                  fill="none"
                  stroke={ink}
                  strokeWidth={row.us ? 1.3 : 1}
                  strokeOpacity={row.us ? 0.85 : 0.55}
                  strokeLinecap="round"
                />
                <path
                  d={penBox(r, LX, y, w, h)}
                  fill="none"
                  stroke={ink}
                  strokeWidth="1.4"
                  strokeLinecap="round"
                />
                <path
                  d={penBox(r, LX, y, w, h)}
                  fill="none"
                  stroke={ink}
                  strokeWidth="0.8"
                  strokeOpacity="0.6"
                  strokeLinecap="round"
                />
              </g>
              <text
                x={LX + w + 10}
                y={y + h / 2 + 6}
                fontSize="20"
                fill={row.us ? "var(--ink)" : "var(--ink-dim)"}
                className="font-hand transition-opacity duration-500"
                style={{
                  opacity: seen ? 1 : 0,
                  transitionDelay: `${i * 160 + 700}ms`,
                }}
              >
                {row.text}
              </text>
            </g>
          );
        })}
      </svg>
      {note && (
        <p className="mt-2 font-hand text-[19px] leading-snug text-ink-dim">
          {note}
        </p>
      )}
    </div>
  );
}

const BENCH: {
  id: string;
  title: string;
  meta: string;
  max: number;
  rows: SketchRow[];
  note: React.ReactNode;
  foot: string;
}[] = [
  {
    id: "ovh",
    title: "requests per second, 64 connections",
    meta: "more is better",
    max: 140000,
    rows: [
      { label: "direct", value: 140000, text: "~140k" },
      { label: "inferoute", value: 65000, text: "~65k", us: true },
      { label: "+ auth", value: 62000, text: "~62k" },
      { label: "+ redis limit", value: 35000, text: "~35k" },
    ],
    note: "still tens of thousands a second, far more than any GPU behind it",
    foot: "near-zero-latency mock backend, medians of 3 runs",
  },

  {
    id: "slow",
    title: "throughput with one slow backend",
    meta: "more is better",
    max: 560,
    rows: [
      { label: "round_robin", value: 196, text: "196/s" },
      { label: "least_pending", value: 473, text: "473/s" },
      { label: "least_latency", value: 519, text: "519/s", us: true },
    ],
    note: "round robin keeps feeding the slow one and everything waits",
    foot: "24 connections, 3 backends at 40 ms, 1 at 160 ms, medians of 5",
  },
  {
    id: "cache",
    title: "same prompt, asked twice",
    meta: "less is better",
    max: 706,
    rows: [
      { label: "cache miss", value: 705.7, text: "705.7 ms" },
      { label: "cache hit", value: 0.8, text: "0.80 ms", us: true },
    ],
    note: "a hit never reaches the GPU",
    foot: "measured on 0.1.0, backend delayed 700 ms, 20 trials",
  },
];

export function BenchmarkSketches() {
  return (
    <div className="grid gap-4 md:grid-cols-2">
      {BENCH.map((b) => (
        <Panel
          key={b.id}
          title={b.title}
          meta={b.meta}
          footer={<span>{b.foot}</span>}
        >
          <SketchBars id={b.id} rows={b.rows} max={b.max} note={b.note} />
        </Panel>
      ))}
    </div>
  );
}
