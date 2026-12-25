import { HomeTwo } from '@/components/home-two'

// Homepage 2 runs edge to edge, so it steps out of the layout's centered column and its padding.
export default function Landing() {
  return (
    <div className="-mb-16 -mt-6 ml-[calc(50%-50vw)] w-screen">
      <HomeTwo />
    </div>
  )
}
