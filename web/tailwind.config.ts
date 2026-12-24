import type { Config } from 'tailwindcss'

// Theme colours are CSS variables; <alpha-value> lets opacity modifiers like bg-route/10 work on them too.
const tone = (name: string) => `color-mix(in srgb, var(--${name}) calc(<alpha-value> * 100%), transparent)`

const config: Config = {
  content: ['./app/**/*.{ts,tsx}', './components/**/*.{ts,tsx}'],
  darkMode: ['selector', '[data-theme="dark"]'],
  theme: {
    extend: {
      colors: Object.fromEntries(
        ['void', 'panel', 'panel-2', 'line', 'ink', 'ink-body', 'ink-dim', 'route', 'cache', 'alert', 'warn', 'ok'].map((n) => [n, tone(n)]),
      ),
      fontFamily: {
        display: ['var(--font-sans)', 'system-ui', 'sans-serif'],
        sans: ['var(--font-sans)', 'system-ui', 'sans-serif'],
        mono: ['var(--font-mono)', 'ui-monospace', 'monospace'],
        script: ['var(--font-script)', 'cursive'],
        hand: ['var(--font-hand)', 'cursive'],
      },
      borderRadius: {
        DEFAULT: '0.375rem',
      },
      keyframes: {
        'led-pulse': {
          '0%, 100%': { opacity: '1' },
          '50%': { opacity: '0.35' },
        },
        pip: {
          '0%': { left: '0%', opacity: '0' },
          '8%': { opacity: '1' },
          '92%': { opacity: '1' },
          '100%': { left: '100%', opacity: '0' },
        },
      },
      animation: {
        'led-pulse': 'led-pulse 1.8s ease-in-out infinite',
        pip: 'pip 2.4s linear infinite',
      },
    },
  },
  plugins: [],
}

export default config
