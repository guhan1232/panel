export interface CodeBlockProps {
  code: string
  language?: string
  className?: string
}

export function CodeBlock({ code, language, className = '' }: CodeBlockProps) {
  return (
    <pre className={`overflow-auto rounded-lg bg-surface-secondary p-3 font-mono text-xs text-foreground ${className}`}>
      {language ? <div className="mb-2 text-[10px] uppercase text-muted">{language}</div> : null}
      <code>{code}</code>
    </pre>
  )
}
