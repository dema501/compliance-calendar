import type { DayCompliance } from "@/api/client";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  formatDayAriaLabel,
  formatFullDate,
  formatSyncCount,
  formatWearHours,
  getDayNumber,
  isOutsideMonth,
} from "@/lib/calendar";
import { cn } from "@/lib/utils";
import {
  MetCheckIcon,
  UnmetExclamationIcon,
  WatchSyncIcon,
  WatchWearIcon,
} from "./ComplianceIcons";

export interface DayCellProps {
  day: DayCompliance;
  selectedMonth: string;
  asOf: string;
}

export function DayCell({ day, selectedMonth, asOf }: DayCellProps) {
  const isToday = day.date === asOf;
  const outsideMonth = isOutsideMonth(day.date, selectedMonth);
  const dayNumber = getDayNumber(day.date);
  const ariaLabel = formatDayAriaLabel(day, isToday, outsideMonth);

  const isMet = day.state === "MET";
  const isUnmet = day.state === "UNMET";
  const isNoActivity = day.state === "NO_ACTIVITY";
  const isWaitingToSync = day.state === "WAITING_TO_SYNC";
  const showTooltip = isMet || isUnmet || isWaitingToSync;

  const cellContent = (
    <div
      role="gridcell"
      tabIndex={showTooltip ? 0 : -1}
      aria-label={ariaLabel}
      aria-current={isToday ? "date" : undefined}
      data-date={day.date}
      data-state={day.state}
      data-outside-month={outsideMonth ? "true" : "false"}
      data-today={isToday ? "true" : "false"}
      className={cn(
        "relative flex min-h-[108px] flex-col justify-between border-r border-b border-[#DCDCDC] p-2.5 transition-opacity outline-none focus-visible:z-10 focus-visible:ring-2 focus-visible:ring-[#0E7C61] focus-visible:ring-inset",
        isMet && "bg-[#D2EDD9]",
        isUnmet && "bg-[#F8DFC2]",
        !isMet && !isUnmet && "bg-white",
        outsideMonth && "opacity-65",
      )}
    >
      {/* Top Row: Day number (or Today pill) + State Badge (Checkmark / Exclamation) */}
      <div className="flex items-start justify-between gap-1">
        {isToday ? (
          <span className="inline-flex size-7 items-center justify-center rounded-full bg-[#0E7C61] text-sm font-bold text-white">
            {dayNumber}
          </span>
        ) : (
          <span
            className={cn(
              "inline-flex min-w-5 items-center text-sm leading-6",
              outsideMonth
                ? "font-normal text-[#6B7280]"
                : "font-bold text-[#1F2937]",
            )}
          >
            {dayNumber}
          </span>
        )}

        {isMet && (
          <span
            title="Daily compliance met"
            className="inline-flex size-5 items-center justify-center text-[#0E7C61]"
          >
            <MetCheckIcon className="size-4" />
          </span>
        )}

        {isUnmet && (
          <span
            title="Daily compliance unmet"
            className="inline-flex size-5 items-center justify-center text-[#6E3208]"
          >
            <UnmetExclamationIcon className="size-4" />
          </span>
        )}
      </div>

      {/* Bottom Row: Indicators or Status Pill */}
      {(isMet || isUnmet) && (
        <div className="mt-auto flex items-center justify-end gap-1.5 pt-2">
          {/* Watch Wear Indicator */}
          <span
            data-indicator="wear"
            data-met={day.wear.met ? "true" : "false"}
            className={cn(
              "inline-flex items-center justify-center",
              isUnmet && day.wear.met
                ? "size-7 rounded-full bg-[#D2EDD9] text-[#0E7C61]"
                : day.wear.met
                  ? "size-6 text-[#0E7C61]"
                  : "size-6 text-[#6E3208]",
            )}
          >
            <WatchWearIcon className="size-5" />
          </span>

          {/* Watch Sync Indicator */}
          <span
            data-indicator="sync"
            data-met={day.sync.met ? "true" : "false"}
            className={cn(
              "inline-flex items-center justify-center",
              isUnmet && day.sync.met
                ? "size-7 rounded-full bg-[#D2EDD9] text-[#0E7C61]"
                : day.sync.met
                  ? "size-6 text-[#0E7C61]"
                  : "size-6 text-[#6E3208]",
            )}
          >
            <WatchSyncIcon className="size-5" />
          </span>
        </div>
      )}

      {isNoActivity && (
        <div className="mt-auto pt-2">
          <div className="w-full rounded-[6px] bg-[#F5F6F7] px-2.5 py-1.5 text-xs font-normal text-[#262626]">
            No watch activity
          </div>
        </div>
      )}

      {isWaitingToSync && (
        <div className="mt-auto pt-2">
          <div className="w-full rounded-[6px] bg-[#F5F6F7] px-2.5 py-1.5 text-xs font-normal text-[#262626]">
            Waiting to sync
          </div>
        </div>
      )}
    </div>
  );

  if (!showTooltip) {
    return cellContent;
  }

  return (
    <Tooltip>
      <TooltipTrigger render={cellContent} />
      <TooltipContent
        side="top"
        className="flex flex-col gap-1 px-3 py-2 text-xs"
      >
        <span className="font-semibold">
          {formatFullDate(day.date)}
          {isToday ? " (Today)" : ""}
        </span>
        <span>
          Watch wear: {formatWearHours(day.wear.hours)} (
          {day.wear.met ? "Met ≥16h" : "Unmet <16h"})
        </span>
        <span>
          Watch sync: {formatSyncCount(day.sync.count)} (
          {day.sync.met ? "Met ≥1 sync" : "Unmet 0 syncs"})
        </span>
      </TooltipContent>
    </Tooltip>
  );
}
