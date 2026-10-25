import {
  MetCheckIcon,
  UnmetExclamationIcon,
  WatchSyncIcon,
  WatchWearIcon,
} from "./ComplianceIcons";

export function CalendarLegend() {
  return (
    <div
      aria-label="Compliance calendar legend"
      className="flex flex-wrap items-center gap-6 text-sm text-[#1F2937]"
    >
      <div className="flex items-center gap-2">
        <WatchWearIcon className="size-5 text-[#1F2937]" />
        <span>Watch wear</span>
      </div>

      <div className="flex items-center gap-2">
        <WatchSyncIcon className="size-5 text-[#1F2937]" />
        <span>Watch sync</span>
      </div>

      <div className="flex items-center gap-2">
        <span
          aria-hidden="true"
          className="inline-flex size-6 items-center justify-center rounded-full bg-[#D2EDD9] text-[#0E7C61]"
        >
          <MetCheckIcon className="size-3.5" />
        </span>
        <span>Met</span>
      </div>

      <div className="flex items-center gap-2">
        <span
          aria-hidden="true"
          className="inline-flex size-6 items-center justify-center rounded-full bg-[#F8DFC2] text-[#6E3208]"
        >
          <UnmetExclamationIcon className="size-3.5" />
        </span>
        <span>Unmet</span>
      </div>
    </div>
  );
}
