import { cn, toPersianDigits } from '@tekma/ui';
import { templateSegments } from './params';

/** A template body with `{n}` parameters as indigo chips. */
export function TemplateBody({ body, className }: { body: string; className?: string }) {
  return (
    <p dir="auto" className={cn('text-sm leading-7 break-words whitespace-pre-wrap', className)}>
      {templateSegments(body).map((s, i) =>
        s.param === undefined ? (
          <span key={i}>{s.text}</span>
        ) : (
          <span
            key={i}
            title={`متغیر ${toPersianDigits(s.param + 1)}`}
            className="mx-0.5 inline-flex items-center rounded-md bg-primary-soft px-1.5 font-mono text-[0.75rem] leading-6 font-bold text-primary"
            dir="ltr"
          >
            {`{${s.param}}`}
          </span>
        ),
      )}
    </p>
  );
}
