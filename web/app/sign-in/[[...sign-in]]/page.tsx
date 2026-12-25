import { SignIn } from '@clerk/nextjs'
import { AuthShell } from '@/components/auth-shell'

export default function SignInPage() {
  return (
    <AuthShell title="Welcome back" note="Sign in to reach your gateways, the dashboard and the playground.">
      <SignIn />
    </AuthShell>
  )
}
