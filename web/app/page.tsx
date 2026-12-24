import Link from 'next/link'
import { DottedRibbon } from '@/components/dotted-ribbon'
import {
  AffinityGrids,
  BenchmarkSketches,
  FailoverStream,
  GatewayDiagram,
  InstallLine,
  InstallTabs,
  Panel,
  RequestTrace,
  SlowBackendChart,
} from '@/components/landing'

const GITHUB = 'https://github.com/Rakshit-gen/inferoute'

const needs = [
  { k: 'You run more than one GPU server', v: 'Your apps call one endpoint. inferoute spreads the work across every server running the model.' },
  { k: 'A server goes down', v: 'Requests move to a healthy one before your users see an error, and never run twice.' },
  { k: 'Long chats get slow', v: 'Each conversation goes back to the server that already has it cached, so follow-up turns start faster.' },
  { k: 'Several teams share one cluster', v: 'Give each team a key with its own rate limit, token budget and allowed models.' },
]

// What the gateway does with each upstream outcome. From internal/proxy and the 0.4.0 changelog.
const outcomes = [
  { code: 'connection refused', then: 'retried on another backend', retry: true },
  { code: '429 · 503', then: 'retried on another backend', retry: true },
  { code: '521 522 523 530', then: 'retried, caller gets a JSON 502 instead of a CDN error page', retry: true },
  { code: '502 · 524', then: 'returned as is: the backend may already be generating', retry: false },
  { code: '504 · timeout', then: 'returned, and the backend is charged the full timeout', retry: false },
]

const overhead = [
  { row: 'Direct to backend', rps: '~140,000', p50: '0.4', p99: '1.6' },
  { row: 'Through inferoute', rps: '~65,000', p50: '0.9', p99: '2.9', us: true },
  { row: '+ API-key auth', rps: '~62,000', p50: '0.9', p99: '2.9' },
  { row: '+ rate limit, in-process', rps: '~64,000', p50: '0.9', p99: '2.9' },
  { row: '+ rate limit, Redis', rps: '~35,000', p50: '1.9', p99: '3.3' },
]

const ops = [
  { k: '/metrics', v: 'Prometheus: time to first byte, gap between stream chunks, output tokens per second, per backend.' },
  { k: 'OTLP', v: 'OpenTelemetry traces. Each backend attempt is a span, and the backend gets a traceparent for it.' },
  { k: 'SIGHUP', v: 'Reloads the config. A broken file is refused and the running one keeps serving.' },
  { k: 'SIGTERM', v: 'Drain delay, then waits for open streams to finish.' },
  { k: '/admin/', v: 'Drain a backend before a restart, reload, and see every backend’s state.' },
  { k: '-check', v: 'Validates a config file before you deploy it.' },
]

const faq = [
  {
    q: 'Which inference servers does it work with?',
    a: 'Anything that speaks the OpenAI API, including vLLM, SGLang, llama.cpp and Ollama.',
  },
  {
    q: 'Is it a hosted service?',
    a: 'No. It is one Go binary you run next to your servers, configured by one JSON file. MIT licensed.',
  },
  {
    q: 'Can I try it without a GPU?',
    a: 'Yes. scripts/local-stack.sh starts the gateway in front of two mock backends that stream replies back.',
  },
  {
    q: 'Does it slow responses down?',
    a: 'About 0.5 ms at p50. Streams are passed through chunk by chunk, never buffered.',
  },
]

function Head({ title, children }: { title: React.ReactNode; children?: React.ReactNode }) {
  return (
    <div className="max-w-xl">
      <h2 className="font-display text-[1.75rem] font-semibold leading-[1.1] tracking-[-0.02em] sm:text-[2.4rem]">{title}</h2>
      {children && <div className="mt-4 space-y-3 leading-relaxed text-ink-dim">{children}</div>}
    </div>
  )
}

// One word per heading set in script, the way you'd write it by hand on a whiteboard.
function S({ children }: { children: React.ReactNode }) {
  return <span className="font-script text-[1.32em] font-normal leading-[0.8] tracking-normal">{children}</span>
}

// Highlighter pass over a phrase.
function Mark({ children }: { children: React.ReactNode }) {
  return (
    <span className="bg-[linear-gradient(transparent_55%,#fde58a_55%,#fde58a_92%,transparent_92%)] px-0.5 text-ink">
      {children}
    </span>
  )
}

// Wobbly pen underline.
function Squiggle({ children }: { children: React.ReactNode }) {
  return (
    <span className="relative inline-block whitespace-nowrap">
      {children}
      <svg viewBox="0 0 300 14" preserveAspectRatio="none" className="absolute -bottom-2 left-0 h-3 w-full" aria-hidden="true">
        <path
          d="M3 9 C 40 3, 70 12, 110 7 S 180 3, 220 8 S 280 10, 297 5"
          fill="none"
          stroke="currentColor"
          strokeWidth="3"
          strokeLinecap="round"
        />
      </svg>
    </span>
  )
}

// A handwritten margin note with an arrow pointing at the thing it talks about.
function Note({ children, arrow, className = '' }: { children: React.ReactNode; arrow: 'left' | 'down' | 'downleft'; className?: string }) {
  const paths = {
    left: 'M58 22 C 40 10, 22 12, 6 20 M6 20 l9 -7 M6 20 l10 4',
    down: 'M30 4 C 22 18, 24 30, 32 44 M32 44 l-9 -5 M32 44 l2 -10',
    downleft: 'M56 6 C 44 20, 30 30, 10 40 M10 40 l4 -10 M10 40 l11 1',
  }
  const svg = (
    <svg viewBox="0 0 64 48" className="h-10 w-14 shrink-0 text-ink-dim" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
      <path d={paths[arrow]} />
    </svg>
  )
  return (
    <div className={`pointer-events-none absolute hidden select-none items-center gap-1 font-hand text-[21px] leading-tight text-ink-dim lg:flex ${className}`}>
      {arrow === 'left' && svg}
      <span className={arrow === 'left' ? '-rotate-3' : 'rotate-2'}>{children}</span>
      {arrow !== 'left' && svg}
    </div>
  )
}

const split = 'grid gap-10 [&>*]:min-w-0 lg:grid-cols-[0.9fr_1.1fr] lg:items-start lg:gap-14'

export default function Landing() {
  return (
    <div>
      {/* hero */}
      <section className="relative pb-24 pt-12 sm:pb-32 sm:pt-20">
        {/* the ribbon lives only here, full bleed behind the hero copy */}
        <DottedRibbon className="absolute -top-6 left-1/2 h-[640px] w-screen -translate-x-1/2 [mask-image:linear-gradient(to_bottom,black_70%,transparent)]" />
        <div className="relative mx-auto max-w-3xl text-center">
          <h1 className="font-display text-[2.3rem] font-semibold leading-[1.05] tracking-[-0.03em] sm:text-[4rem]">
            <S>One</S> OpenAI endpoint for all your <Squiggle>GPU servers</Squiggle>
          </h1>
          <p className="mx-auto mt-6 max-w-xl text-[17px] leading-relaxed text-ink-dim sm:text-lg">
            inferoute is an open source gateway for self-hosted models. Point your apps at it, and it sends every request to
            a healthy server, <Mark>retries the ones that fail</Mark>, and keeps long chats fast.
          </p>
          <div className="mt-9 flex flex-wrap items-center justify-center gap-3">
            <a href="#install" className="key key-ink group h-11 gap-2 pl-5 pr-4">
              Get started
              <span aria-hidden className="transition-transform duration-200 group-hover:translate-x-0.5">
                →
              </span>
            </a>
            <a href={GITHUB} target="_blank" rel="noreferrer" className="key h-11 gap-2 px-5">
              <svg aria-hidden viewBox="0 0 16 16" className="h-4 w-4" fill="currentColor">
                <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z" />
              </svg>
              View on GitHub
            </a>
          </div>
          <div className="mt-6 flex justify-center">
            <div className="relative w-full max-w-xl">
              <InstallLine />
              <Note arrow="left" className="left-full top-1/2 ml-2 w-56 -translate-y-1/2">
                no GPU? runs on a laptop too
              </Note>
            </div>
          </div>
        </div>
        <div className="relative mt-16 sm:mt-20">
          <GatewayDiagram />
        </div>
      </section>

      <div className="ruled">
      {/* who it is for */}
      <section>
        <Head title="Use it when" />
        <dl className="mt-10 grid gap-x-14 sm:grid-cols-2">
          {needs.map((n) => (
            <div key={n.k} className="border-t border-line py-5">
              <dt className="font-medium text-ink">{n.k}</dt>
              <dd className="mt-1.5 text-sm leading-relaxed text-ink-dim">{n.v}</dd>
            </div>
          ))}
        </dl>
      </section>

      {/* drop-in */}
      <section className={split}>
        <Head title={<>Change <S>one line</S> in your code</>}>
          <p>
            Your servers already speak the OpenAI API, and so does inferoute. Point any OpenAI SDK at the gateway and the
            rest of your code stays the same.
          </p>
        </Head>
        <div className="relative">
          <Note arrow="downleft" className="-top-12 right-6 flex-row-reverse">
            the only change
          </Note>
        <Panel title="app.py" meta="Python · OpenAI SDK">
          <pre className="overflow-x-auto font-mono text-[12.5px] leading-relaxed text-ink-dim">
            <span className="text-ink">from</span> openai <span className="text-ink">import</span> OpenAI{'\n\n'}
            client = OpenAI({'\n'}
            {'    '}
            <span className="text-route">base_url=&quot;http://inferoute:8081/v1&quot;</span>,{'\n'}
            {'    '}api_key=INFEROUTE_KEY,{'\n'}){'\n\n'}
            client.chat.completions.create(model=<span className="text-ink">&quot;llama3&quot;</span>, ...)
          </pre>
        </Panel>
        </div>
      </section>

      <RequestTrace
        heading={
          <Head title="What happens to one request">
            <p>A chat request for llama3, from the moment it arrives to the last streamed word.</p>
          </Head>
        }
      />

      <section className={split}>
        <Head title="Follow-up turns go back to the server that remembers them">
          <p>
            Every chat turn resends the whole conversation. The server that answered the last turn still has it cached, so
            inferoute sends the next turn there, unless that server is much busier than the rest.
          </p>
          <p>With three gateway replicas, 94 to 97% of follow-ups still found the right server, against 33% by chance.</p>
        </Head>
        <AffinityGrids />
      </section>

      <section className={split}>
        <Head title="A slow server quietly gets less work">
          <p>
            A server sharing its GPU with another job doesn’t fail a health check. It just gets slow. inferoute tracks how
            long each one takes to start answering and sends less traffic to the slow one.
          </p>
        </Head>
        <SlowBackendChart />
      </section>

      <section>
        <Head title={<>When a server <S>dies</S>, the others pick up its work</>}>
          <p>
            A real run: one of three servers was killed partway through and started again later. Its share moved to the
            other two within a second, and it was back in rotation two seconds after it came up. Hover the chart to read
            each second.
          </p>
        </Head>
        <div className="dotgrid relative mt-16">
          <Note arrow="down" className="-top-12 left-[30%]">
            vllm-b killed here
          </Note>
          <FailoverStream />
        </div>
      </section>

      <section className={split}>
        <Head title={<>Retries that <S>never</S> charge you twice</>}>
          <p>
            A retry is only safe if the first server never started on the request. Once it might have, the request stays
            put, because generating the answer twice means paying for it twice.
          </p>
          <p>In a test that killed one of two servers mid-run, 0 of about 700,000 requests failed.</p>
        </Head>
        <Panel title="what inferoute does with each failure" meta="retried / returned">
          <ul className="font-mono text-[12.5px]">
            {outcomes.map((o) => (
              <li key={o.code} className="flex items-baseline gap-4 border-t border-line py-2.5 first:border-t-0 first:pt-0 last:pb-0">
                <span className={`w-36 shrink-0 ${o.retry ? 'text-route' : 'text-ink'}`}>{o.code}</span>
                <span className="text-ink-dim">{o.then}</span>
              </li>
            ))}
          </ul>
        </Panel>
      </section>

      <section className={split}>
        <Head title={<>Under a <S>millisecond</S> in the middle</>}>
          <p>
            The gateway adds about 0.5 ms at p50 and 1.2 ms at p99. A model takes hundreds of milliseconds to answer, so
            you won’t notice it.
          </p>
        </Head>
        <Panel title="gateway overhead" meta="64 connections · medians of 3 runs" flush>
          <table className="w-full font-mono text-[12.5px]">
            <thead>
              <tr className="text-left text-[12px] text-ink-dim">
                <th className="px-4 py-3 font-normal sm:px-5" />
                <th className="py-3 text-right font-normal">req/s</th>
                <th className="py-3 text-right font-normal">p50 ms</th>
                <th className="py-3 pr-4 text-right font-normal sm:pr-5">p99 ms</th>
              </tr>
            </thead>
            <tbody>
              {overhead.map((r) => (
                <tr key={r.row} className={`border-t border-line ${r.us ? 'text-route' : 'text-ink-dim'}`}>
                  <td className={`px-4 py-3 sm:px-5 ${r.us ? '' : 'text-ink'}`}>{r.row}</td>
                  <td className="py-3 text-right tabular-nums">{r.rps}</td>
                  <td className="py-3 text-right tabular-nums">{r.p50}</td>
                  <td className="py-3 pr-4 text-right tabular-nums sm:pr-5">{r.p99}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Panel>
      </section>

      <section className={split}>
        <Head title={<>A budget for every <S>team</S></>}>
          <p>
            Each API key gets its own rate limit, token budget, concurrency cap, allowed models and priority. The batch job
            waits behind people, and an intern key stays on the small model.
          </p>
          <p>Limits can be shared across gateway replicas through Redis.</p>
        </Head>
        <Panel title="config.json" meta="api_keys">
          <pre className="overflow-x-auto font-mono text-[12.5px] leading-relaxed text-ink-dim">
{`"api_keys": [
  {
    "key": "\${BATCH_KEY}",
    "name": "batch",
    "models": ["llama3"],
    "rate_limit": { "requests_per_second": 2, "burst": 4 },
    "budget_tokens": 5000000,
    "max_concurrent": 16
  }
]`}
          </pre>
        </Panel>
      </section>

      <section>
        <Head title={<>The <S>numbers</S></>}>
          <p>
            Every figure here comes from cmd/loadtest on one dev machine, with the load generator, mock backends and
            gateway sharing the same cores. Compare one bar with another, not with your own hardware.
          </p>
        </Head>
        <div className="mt-10">
          <BenchmarkSketches />
        </div>
      </section>

      <section>
        <Head title="Ready for production" />
        <dl className="mt-10 grid gap-x-14 sm:grid-cols-2">
          {ops.map((o) => (
            <div key={o.k} className="flex gap-5 border-t border-line py-4">
              <dt className="w-20 shrink-0 font-mono text-[13px] text-ink">{o.k}</dt>
              <dd className="text-sm leading-relaxed text-ink-dim">{o.v}</dd>
            </div>
          ))}
        </dl>
      </section>

      <section className={split}>
        <Head title="Questions" />
        <dl>
          {faq.map((f) => (
            <div key={f.q} className="border-t border-line py-5">
              <dt className="font-medium text-ink">{f.q}</dt>
              <dd className="mt-1.5 text-sm leading-relaxed text-ink-dim">{f.a}</dd>
            </div>
          ))}
        </dl>
      </section>

      <section id="install" className={`${split} scroll-mt-20`}>
        <Head title="Install">
          <p>
            Then add the gateway on{' '}
            <Link href="/connections" className="text-ink underline decoration-line underline-offset-4 hover:decoration-route">
              Connections
            </Link>{' '}
            to watch its servers, traffic and cache hits from this dashboard.
          </p>
        </Head>
        <InstallTabs />
      </section>

      <footer className="flex flex-wrap items-center justify-between gap-3 font-mono text-xs text-ink-dim">
        <span>inferoute v0.4.0 · MIT</span>
        <span className="flex gap-5">
          <Link href="/docs" className="hover:text-ink">
            docs
          </Link>
          <a href={`${GITHUB}/blob/main/CHANGELOG.md`} className="hover:text-ink">
            changelog
          </a>
          <a href={GITHUB} className="hover:text-ink">
            github
          </a>
        </span>
      </footer>
      </div>
    </div>
  )
}
