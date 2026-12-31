import { useState, useEffect } from 'react'
import { Dialog, DialogClose, DialogPopup, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { apiFetch } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { RouterBrand } from '@/components/router-brand'

export function UpdatesDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const [version, setVersion] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    let cancelled = false
    void apiFetch<{ version: string }>('/api/settings/version')
      .then((data) => {
        if (!cancelled) setVersion(data.version)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [open])

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup maxWidth="max-w-md">
        <DialogTitle>About OpenLLMRouter</DialogTitle>
        <div className="my-5">
          <RouterBrand linked={false} />
          {version && <p className="mt-2 text-sm text-muted-foreground">Build {version}</p>}
        </div>
        <DialogDescription>
          Independent local development build. No remote update channel is configured. Update from your local source
          repository and rebuild, or rebuild the local Docker image.
        </DialogDescription>
        <div className="mt-5 flex justify-end">
          <DialogClose render={<Button variant="outline" />}>Close</DialogClose>
        </div>
      </DialogPopup>
    </Dialog>
  )
}
