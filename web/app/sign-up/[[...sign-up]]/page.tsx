import { SignUp } from '@clerk/nextjs'
import { AuthShell } from '@/components/auth-shell'

export default function SignUpPage() {
  return (
    <AuthShell title="Create an account" note="Add your gateway once and watch every request it routes.">
      <SignUp />
    </AuthShell>
  )
}
