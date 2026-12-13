export function ConfirmQuestion({ template, name }: { template: string; name: string }) {
  const [before, after] = template.split('{name}');
  return (
    <span className="min-w-0 [overflow-wrap:anywhere]">
      {before}
      <code className="rounded bg-[var(--code-bg)] px-1 py-0.5 box-decoration-clone font-mono text-[0.94em] font-medium">
        {name}
      </code>
      {after}
    </span>
  );
}
