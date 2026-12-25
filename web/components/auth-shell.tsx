// Sign in and sign up sit on the blue system's Surface gradient, like the 404 page.
export function AuthShell({ title, note, children }: { title: string; note: string; children: React.ReactNode }) {
  return (
    <div className="relative flex min-h-[78vh] flex-col items-center justify-center gap-8 py-10 text-center">
      <div aria-hidden className="absolute -top-6 bottom-0 left-1/2 w-screen -translate-x-1/2 bg-[radial-gradient(110%_95%_at_0%_108%,#5681C2_0%,#9DBBF0_22%,#D5E4FF_48%,#F5F9FF_74%,#FFFFFF_100%)]" />
      <div className="relative">
        <h1 className="font-display text-[40px] font-medium leading-[1.05] tracking-[-0.035em] text-ink sm:text-[48px]">{title}</h1>
        <p className="mx-auto mt-3 max-w-sm text-[17px] text-ink-dim">{note}</p>
      </div>
      <div className="relative">{children}</div>
    </div>
  )
}
