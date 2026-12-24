import { Arrow } from '@/components/arrow'
import Link from 'next/link'
import { HeroShader } from '@/components/hero-shader'
import { ScrollProgress } from '@/components/scroll-progress'
import { FailoverSequence, ScrollLoop, StrategyRail, WordReveal } from '@/components/scroll-fx'
import {
  AffinityGrids,
  BenchmarkSketches,
  GatewayDiagram,
  InstallLine,
  InstallTabs,
  Panel,
} from '@/components/landing'
import { OpsList } from '@/components/ops-list'

const GITHUB = 'https://github.com/Rakshit-gen/inferoute'

// What the gateway does with each upstream outcome. From internal/proxy and the 0.4.0 changelog.
const outcomes = [
  { code: 'connection refused', then: 'retried on another backend', retry: true },
  { code: '429, 503', then: 'retried on another backend', retry: true },
  { code: '521 522 523 530', then: 'retried, caller gets a JSON 502 instead of a CDN error page', retry: true },
  { code: '502, 524', then: 'returned as is: the backend may already be generating', retry: false },
  { code: '504, timeout', then: 'returned, and the backend is charged the full timeout', retry: false },
]

const ops = [
  { k: '/metrics', v: 'Prometheus: time to first byte, gap between stream chunks, output tokens per second, per backend.' },
  { k: 'OTLP', v: 'OpenTelemetry traces. Each backend attempt is a span, and the backend gets a traceparent for it.' },
  { k: 'SIGHUP', v: 'Reloads the config. A broken file is refused and the running one keeps serving.' },
  { k: 'SIGTERM', v: 'Drain delay, then waits for open streams to finish.' },
  { k: '/admin/', v: 'Drain a backend before a restart, reload, and see every backend’s state.' },
  { k: '-check', v: 'Validates a config file before you deploy it.' },
]

function Head({ title, center, children }: { title: React.ReactNode; center?: boolean; children?: React.ReactNode }) {
  return (
    <div className={center ? 'mx-auto max-w-2xl text-center' : 'max-w-xl'}>
      <h2 className="font-display text-[1.75rem] font-semibold leading-[1.1] tracking-[-0.02em] text-ink-dim sm:text-[2.4rem]">{title}</h2>
      {children && <div className="mt-4 space-y-3 leading-relaxed text-ink-dim">{children}</div>}
    </div>
  )
}

// Two-tone headings: the phrase that matters in full ink, the rest of the line steps back.
function S({ children }: { children: React.ReactNode }) {
  return <span className="text-ink">{children}</span>
}

const split = 'grid gap-10 [&>*]:min-w-0 lg:grid-cols-[0.9fr_1.1fr] lg:items-start lg:gap-14'
// the same split with the panel on the left, to vary the rhythm down the page
const flip = 'grid gap-10 [&>*]:min-w-0 lg:grid-cols-[1.1fr_0.9fr] lg:items-start lg:gap-14 lg:[&>*:first-child]:order-2'

// Measured numbers, all from the README benchmarks.
const stats = [
  ['0.5 ms', 'added at p50 by the gateway'],
  ['0', 'failed requests of ~700k with a server killed mid-run'],
  ['0.80 ms', 'for a cache hit, against 705.7 ms for a miss'],
  ['93.5%', 'prefix cache hits with prefix_affinity, 71.5% with round robin'],
]

export default function Landing() {
  return (
    <div>
      <ScrollProgress />
      <ScrollLoop />
      {/* hero */}
      <section className="relative pb-24 pt-12 sm:pb-32 sm:pt-20">
        {/* shader behind the hero copy */}
        <HeroShader className="absolute -top-6 left-1/2 h-[640px] w-screen -translate-x-1/2 [mask-image:linear-gradient(to_bottom,black_70%,transparent)]" />
        <div className="relative mx-auto max-w-3xl text-center">
          <h1 className="font-display text-[2.3rem] font-semibold leading-[1.05] tracking-[-0.03em] text-ink-dim sm:text-[4rem]">
            <S>One OpenAI endpoint</S> for all your GPU servers
          </h1>
          <p className="mx-auto mt-6 max-w-xl text-[17px] leading-relaxed text-ink-dim sm:text-lg">
            inferoute is an open source gateway for self-hosted models. Point your apps at it, and it sends every request to
            a healthy server, retries the ones that fail, and keeps long chats fast.
          </p>
          <div className="mt-9 flex flex-wrap items-center justify-center gap-3">
            <a href="#install" className="key key-ink h-11 gap-2 pl-5 pr-4">
              Get started
              <Arrow />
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
              <p className="mt-3 text-[13px] text-ink-dim">No GPU? It runs on a laptop too, against mock servers.</p>
            </div>
          </div>
        </div>
        <div className="relative mt-16 sm:mt-20">
          <GatewayDiagram />
        </div>
      </section>

      <div className="ruled">
      <section>
        <WordReveal
          className="max-w-4xl font-display text-[1.65rem] font-medium leading-[1.3] tracking-[-0.02em] text-ink sm:text-[2.5rem]"
          text="Every model you host ends up behind its own address. inferoute puts one address in front of all of them. It sends each request to the server that will answer fastest, sends the next turn of a chat back to the server that already has it cached, and only retries a request that never started, so nothing is generated twice."
        />
      </section>

      <section className="band !py-0">
        <dl className="grid grid-cols-2 lg:grid-cols-4">
          {stats.map(([n, l], i) => (
            <div key={n} className={`px-2 py-10 sm:px-6 sm:py-14 ${i % 2 ? 'border-l border-line' : ''} ${i > 1 ? 'border-t border-line lg:border-t-0' : ''} ${i === 2 ? 'lg:border-l' : ''}`}>
              <dt className="mono-num font-display text-[2.2rem] font-semibold leading-none tracking-[-0.03em] text-ink sm:text-[3rem]">{n}</dt>
              <dd className="mt-3 max-w-[15rem] text-[14px] leading-snug text-ink-dim">{l}</dd>
            </div>
          ))}
        </dl>
      </section>

      {/* drop-in */}
      <section className={split}>
        <Head title={<><S>Change one line</S> in your code</>}>
          <p>
            Your servers already speak the OpenAI API, and so does inferoute. Point any OpenAI SDK at the gateway and the
            rest of your code stays the same.
          </p>
        </Head>
        <div className="relative">
        <Panel title="app.py" meta="Python, OpenAI SDK">
          <pre className="overflow-x-auto font-mono text-[12.5px] leading-relaxed text-ink-dim">
            <span className="text-ink">from</span> openai <span className="text-ink">import</span> OpenAI{'\n\n'}
            client = OpenAI({'\n'}
            {'    '}
            <span className="text-route">base_url=&quot;http://inferoute:8081/v1&quot;</span>,
            <span aria-hidden className="pointer-events-none absolute ml-2 hidden select-none items-center gap-1.5 font-hand text-[19px] leading-none text-ink lg:inline-flex">
              <svg viewBox="0 0 60 24" className="h-6 w-[60px] -translate-y-0.5 text-route" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
                <path d="M58 16 C 44 4, 22 4, 6 12 M6 12 l8 0.5 M6 12 l4.4 -6.7" />
              </svg>
              the only change
            </span>
            {'\n'}
            {'    '}api_key=INFEROUTE_KEY,{'\n'}){'\n\n'}
            client.chat.completions.create(model=<span className="text-ink">&quot;llama3&quot;</span>, ...)
          </pre>
        </Panel>
        </div>
      </section>

      <StrategyRail
        heading={
          <Head center title={<><S>Five ways</S> to pick a server</>}>
            <p>
              Set one with load_balancing in the config. Each picks among the healthy servers for the model you asked for.
            </p>
          </Head>
        }
      />

      <section className={split}>
        <Head title={<><S>Follow-up turns</S> go back to the server that remembers them</>}>
          <p>
            Every chat turn resends the whole conversation. The server that answered the last turn still has it cached, so
            inferoute sends the next turn there, unless that server is much busier than the rest.
          </p>
          <p>With three gateway replicas, 94 to 97% of follow-ups still found the right server, against 33% by chance.</p>
        </Head>
        <AffinityGrids />
      </section>

      <section>
        <Head center title={<>When a server dies, <S>the others pick up its work</S></>}>
          <p>
            A real run, replayed as you scroll. Each frame follows the requests per second the gateway measured while one
            of three servers was killed and started again.
          </p>
        </Head>
        <FailoverSequence />
      </section>


      <section className={`${split} band`}>
        <Head title={<><S>Retries</S> that never charge you twice</>}>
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

      <section className={flip}>
        <Head title={<><S>A budget</S> for every team</>}>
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

      <section className="band band-ink">
        <Head center title={<><S>The numbers</S></>}>
          <p>
            Every figure here comes from cmd/loadtest on one dev machine, with the load generator, mock backends and
            gateway sharing the same cores. Compare one bar with another, not with your own hardware.
          </p>
        </Head>
        <div className="mt-10">
          <BenchmarkSketches />
        </div>
      </section>

      <section className="band">
        <Head center title={<><S>Ready</S> for production</>} />
        <div className="mt-10 rounded-2xl border border-line bg-panel p-6 shadow-[0_1px_2px_rgb(0_0_0/0.04)] sm:p-10">
          <OpsList ops={ops} />
        </div>
      </section>

      <section id="install" className={`${split} scroll-mt-20`}>
        <Head title={<S>Install</S>}>
          <p>One Go binary you run next to your servers, set up with one JSON file. MIT licensed, not a hosted service.</p>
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

      <section>
        <div className="band-ink cta-card flex flex-col items-start justify-between gap-6 rounded-2xl px-7 py-9 sm:flex-row sm:items-center sm:px-12 sm:py-12">
          <h2 className="font-display text-[1.6rem] font-semibold leading-[1.1] tracking-[-0.02em] text-ink-dim sm:text-[2.2rem]">
            <S>One endpoint</S> in front of
            <br />
            every GPU server you run
          </h2>
          <div className="flex shrink-0 flex-wrap gap-3">
            <a href="#install" className="key key-ink h-11 gap-2 pl-5 pr-4">
              Get started
              <Arrow />
            </a>
            <Link href="/docs" className="key h-11 px-5">
              Read the docs
            </Link>
          </div>
        </div>
      </section>

      <footer className="flex flex-wrap items-center justify-between gap-3 text-[13px] text-ink-dim">
        <span>inferoute v0.4.0, MIT</span>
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
