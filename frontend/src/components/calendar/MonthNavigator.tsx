import { ChevronLeft, ChevronRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  formatMonthTitle,
  isNextMonthDisabled,
  shiftMonth,
} from "@/lib/calendar";

export interface MonthNavigatorProps {
  month: string;
  asOf: string;
  onMonthChange: (nextMonth: string) => void;
}

export function MonthNavigator({
  month,
  asOf,
  onMonthChange,
}: MonthNavigatorProps) {
  const prevMonth = shiftMonth(month, -1);
  const nextMonth = shiftMonth(month, 1);
  const disableNext = isNextMonthDisabled(month, asOf);
  const monthTitle = formatMonthTitle(month);

  return (
    <nav
      aria-label="Calendar month navigation"
      className="flex items-center gap-3"
    >
      <div className="flex items-center gap-1">
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={`Previous month (${formatMonthTitle(prevMonth)})`}
          onClick={() => onMonthChange(prevMonth)}
          className="text-[#1F2937] hover:bg-[#F3F4F6]"
        >
          <ChevronLeft className="size-5" />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          disabled={disableNext}
          aria-label={
            disableNext
              ? `Next month (${formatMonthTitle(nextMonth)}) unavailable for future months`
              : `Next month (${formatMonthTitle(nextMonth)})`
          }
          onClick={() => {
            if (!disableNext) {
              onMonthChange(nextMonth);
            }
          }}
          className="text-[#1F2937] hover:bg-[#F3F4F6] disabled:opacity-35"
        >
          <ChevronRight className="size-5" />
        </Button>
      </div>
      <h2 className="text-lg font-bold tracking-tight text-[#1F2937]">
        {monthTitle}
      </h2>
    </nav>
  );
}
