import { Spinner } from '@heroui/react/spinner'

export function LoadingMask({ active = true }: { active?: boolean }) {
  if (!active) return null
  return (
    <div className="absolute inset-0 z-8 grid place-items-center bg-surface/70">
      <Spinner color="accent" />
    </div>
  )
}
