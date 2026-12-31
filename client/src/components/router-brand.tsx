import { Link } from 'react-router-dom'
import { RadioTower } from 'lucide-react'

export function RouterBrand({ linked = true }: { linked?: boolean }) {
  const content = (
    <>
      <span className="router-brand-mark">
        <RadioTower size={21} strokeWidth={2.2} aria-hidden="true" />
      </span>
      <span className="router-brand-name">
        OpenLLM<span>Router</span>
      </span>
    </>
  )
  return linked ? (
    <Link to="/" className="router-brand" aria-label="OpenLLMRouter home">
      {content}
    </Link>
  ) : (
    <div className="router-brand">{content}</div>
  )
}
