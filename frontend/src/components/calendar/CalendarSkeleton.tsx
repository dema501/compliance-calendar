import { Skeleton } from "@/components/ui/skeleton";
import { WEEKDAY_HEADERS } from "@/lib/calendar";

const SKELETON_CELLS = Array.from({ length: 35 }, (_, i) => i);

export function CalendarSkeleton() {
  return (
    <div
      aria-busy="true"
      aria-label="Loading compliance calendar"
      className="w-full overflow-hidden border-t border-l border-[#DCDCDC] bg-white"
    >
      <div className="grid grid-cols-7 bg-[#F8F8F8]">
        {WEEKDAY_HEADERS.map((weekday) => (
          <div
            key={weekday}
            className="border-r border-b border-[#DCDCDC] px-2 py-2.5 text-center text-xs font-bold tracking-wider text-[#1F2937] uppercase"
          >
            {weekday}
          </div>
        ))}
      </div>

      <div className="grid grid-cols-7">
        {SKELETON_CELLS.map((cellIndex) => (
          <div
            key={cellIndex}
            className="flex min-h-[108px] flex-col justify-between border-r border-b border-[#DCDCDC] bg-white p-2.5"
          >
            <div className="flex items-center justify-between">
              <Skeleton className="size-5 rounded-sm" />
              <Skeleton className="size-4 rounded-full" />
            </div>
            <Skeleton className="h-6 w-full rounded-[6px]" />
          </div>
        ))}
      </div>
    </div>
  );
}
