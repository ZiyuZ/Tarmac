import { InfoTip } from './InfoTip';
import * as React from 'react';
import { cn } from '../../lib/utils';

interface FieldLabelProps {
  htmlFor: string;
  children: string;
  required?: boolean;
  tip?: string;
}

export function FieldLabel({ htmlFor, children, required, tip }: FieldLabelProps) {
  const label = (
    <label
      htmlFor={htmlFor}
      className={cn('block text-xs font-medium text-[var(--text-secondary)]', !tip && 'mb-1')}
    >
      {children}
      {required && (
        <span aria-hidden="true" className="text-[var(--danger-text)]">
          {' '}
          *
        </span>
      )}
    </label>
  );
  if (!tip) return label;
  return (
    <div className="flex items-center gap-1">
      {label}
      <InfoTip label={children} text={tip} />
    </div>
  );
}

export const Input = React.forwardRef<
  HTMLInputElement,
  React.InputHTMLAttributes<HTMLInputElement>
>(({ className, type, ...props }, ref) => (
  <input
    type={type}
    className={cn(
      'flex h-8 w-full rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-[var(--accent)] focus:outline-none disabled:cursor-not-allowed disabled:opacity-60',
      className,
    )}
    ref={ref}
    {...props}
  />
));
Input.displayName = 'Input';

export const Textarea = React.forwardRef<
  HTMLTextAreaElement,
  React.TextareaHTMLAttributes<HTMLTextAreaElement>
>(({ className, ...props }, ref) => (
  <textarea
    className={cn(
      'flex w-full rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-[var(--accent)] focus:outline-none disabled:cursor-not-allowed disabled:opacity-60',
      className,
    )}
    ref={ref}
    {...props}
  />
));
Textarea.displayName = 'Textarea';
