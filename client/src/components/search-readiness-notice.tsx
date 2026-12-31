import { Link } from 'react-router-dom'
import { useI18n } from '@/i18n'
import { searchReadinessHint, type SearchReadiness } from '@/lib/search'

export function SearchReadinessNotice({ data, failed, loading, available, error, onRetry }: {
  data?: SearchReadiness; failed: boolean; loading: boolean; available: boolean
  error?: Error | null; onRetry: () => void
}) {
  const { t } = useI18n()
  if ((loading && !failed) || (available && !failed)) return null
  const hint = searchReadinessHint(data, failed, loading, t)
  return (
    <div role={failed ? 'alert' : 'status'} className="rounded-xl border p-4 text-sm space-y-2">
      <p>{hint}</p>
      {failed && error && <p className="break-words text-xs text-muted-foreground">{error.message}</p>}
      <div className="flex flex-wrap gap-4 text-xs underline">
        <Link to="/keys">{t('nav.keys')}</Link>
        <button type="button" onClick={onRetry}>{t('updates.tryAgain')}</button>
      </div>
    </div>
  )
}
