import type { ReactNode } from 'react';
import type { LucideIcon } from 'lucide-react';
import { Card } from './card';

export function EmptyState({ title, description, icon: Icon, children }: {
  title: string;
  description?: string;
  icon?: LucideIcon;
  children?: ReactNode;
}) {
  return (
    <Card className="border-dashed px-6 py-12 text-center">
      {Icon && <Icon className="mx-auto mb-2 size-6 text-[var(--text-muted)]" />}
      <p className="text-sm font-medium text-[var(--text-secondary)]">{title}</p>
      {description && <p className="mt-1 text-xs text-[var(--text-muted)]">{description}</p>}
      {children && <div className="mt-4">{children}</div>}
    </Card>
  );
}
