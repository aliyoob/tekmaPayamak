import { FlaskConicalIcon } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { IS_MOCK } from '@/lib/config';

export function MockBadgeStatic() {
  if (!IS_MOCK) return null;
  return (
    <Badge variant="outline" className="gap-1">
      <FlaskConicalIcon /> حالت آزمایشی (Mock)
    </Badge>
  );
}
