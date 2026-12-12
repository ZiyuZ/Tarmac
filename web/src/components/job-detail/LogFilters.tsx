import { useI18n } from '../../i18n';
import { isWarningLevel } from '../../logRecord';
import type { LogFilter, LogOptions } from '../../logViewer';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';

interface Props {
  filter: LogFilter;
  options: LogOptions;
  onChange: (filter: LogFilter) => void;
}

export function LogFilters({ filter, options, onChange }: Props) {
  const {
    t: { logViewer: t },
  } = useI18n();
  const { loggers, plain, levels } = options;
  const problems = levels.filter(isWarningLevel);
  return (
    <>
      {(levels.length > 0 || filter.level !== 'all') && (
        <Select value={filter.level} onValueChange={(level) => onChange({ ...filter, level })}>
          <SelectTrigger aria-label={t.level} className="h-8 w-auto max-w-36 gap-1 px-2 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t.allLevels}</SelectItem>
            {(problems.length > 1 || filter.level === 'warn') && (
              <SelectItem value="warn">{t.warn}</SelectItem>
            )}
            {levels.map((level) => (
              <SelectItem key={level} value={level}>
                {level}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
      {(loggers.length + Number(plain) > 1 || filter.source !== 'all') && (
        <Select value={filter.source} onValueChange={(source) => onChange({ ...filter, source })}>
          <SelectTrigger aria-label={t.source} className="h-8 w-auto max-w-36 gap-1 px-2 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent className="max-w-[min(22rem,92vw)] [overflow-wrap:anywhere]">
            <SelectItem value="all">{t.allSources}</SelectItem>
            {plain && <SelectItem value="plain">{t.plain}</SelectItem>}
            {loggers.map((logger) => (
              <SelectItem key={logger} value={'logger:' + logger}>
                {logger}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </>
  );
}
