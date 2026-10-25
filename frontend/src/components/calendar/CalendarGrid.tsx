import type { DayCompliance } from "@/api/client";
import { TooltipProvider } from "@/components/ui/tooltip";
import { formatMonthTitle, WEEKDAY_HEADERS } from "@/lib/calendar";
import { DayCell } from "./DayCell";

export interface CalendarGridProps {
  days: DayCompliance[];
  month: string;
  asOf: string;
}

export function CalendarGrid({ days, month, asOf }: CalendarGridProps) {
  return (
    <TooltipProvider delay={150}>
      <div
        role="grid"
        aria-label={`Compliance calendar for ${formatMonthTitle(month)}`}
        className="w-full overflow-hidden border-t border-l border-[#DCDCDC] bg-white"
      >
        {/* Weekday Column Headers (Sunday to Saturday) */}
        <div role="row" className="grid grid-cols-7 bg-[#F8F8F8]">
          {WEEKDAY_HEADERS.map((weekday) => (
            <div
              key={weekday}
              role="columnheader"
              className="border-r border-b border-[#DCDCDC] px-2 py-2.5 text-center text-xs font-bold tracking-wider text-[#1F2937] uppercase"
            >
              {weekday}
            </div>
          ))}
        </div>

        {/* Calendar Day Cells (28, 35, or 42 days) */}
        <div role="rowgroup" className="grid grid-cols-7">
          {days.map((day) => (
            <DayCell
              key={day.date}
              day={day}
              selectedMonth={month}
              asOf={asOf}
            />
          ))}
        </div>
      </div>
    </TooltipProvider>
  );
}
