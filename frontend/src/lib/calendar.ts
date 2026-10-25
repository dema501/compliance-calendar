import type { DayCompliance } from "@/api/client";

const MONTH_NAMES = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
] as const;

export const WEEKDAY_HEADERS = [
  "SUNDAY",
  "MONDAY",
  "TUESDAY",
  "WEDNESDAY",
  "THURSDAY",
  "FRIDAY",
  "SATURDAY",
] as const;

const MONTH_PATTERN = /^(\d{4})-(0[1-9]|1[0-2])$/;
const DATE_PATTERN = /^(\d{4})-(0[1-9]|1[0-2])-(\d{2})$/;

/**
 * Validates whether a string is a strict YYYY-MM month string.
 */
export function isValidMonth(month: string): boolean {
  return MONTH_PATTERN.test(month);
}

/**
 * Extracts the YYYY-MM month portion of a YYYY-MM-DD date string.
 */
export function monthFromDate(dateStr: string): string {
  return dateStr.slice(0, 7);
}

/**
 * Formats a YYYY-MM string as "October 2026" using plain string parsing (no Date timezone conversion).
 */
export function formatMonthTitle(month: string): string {
  const match = MONTH_PATTERN.exec(month);
  if (!match) {
    return month;
  }
  const year = Number(match[1]);
  const monthIndex = Number(match[2]) - 1;
  return `${MONTH_NAMES[monthIndex]} ${year}`;
}

/**
 * Shifts a YYYY-MM string by deltaMonths (e.g., -1 for previous month, +1 for next month)
 * using pure integer arithmetic with zero timezone conversion.
 */
export function shiftMonth(month: string, deltaMonths: number): string {
  const match = MONTH_PATTERN.exec(month);
  if (!match) {
    return month;
  }
  const year = Number(match[1]);
  const monthIndex = Number(match[2]) - 1;
  const totalMonths = year * 12 + monthIndex + deltaMonths;
  const nextYear = Math.floor(totalMonths / 12);
  const nextMonth = (((totalMonths % 12) + 12) % 12) + 1;
  return `${String(nextYear).padStart(4, "0")}-${String(nextMonth).padStart(2, "0")}`;
}

/**
 * Returns true when the next-month button should be disabled:
 * disabled once the currently displayed month contains or exceeds asOf (month >= asOf.slice(0, 7)).
 */
export function isNextMonthDisabled(month: string, asOf: string): boolean {
  if (!isValidMonth(month) || asOf.length < 7) {
    return false;
  }
  const asOfMonth = asOf.slice(0, 7);
  return month >= asOfMonth;
}

/**
 * Returns true if the given YYYY-MM-DD date falls outside the selected YYYY-MM month.
 */
export function isOutsideMonth(date: string, selectedMonth: string): boolean {
  return !date.startsWith(selectedMonth);
}

/**
 * Extracts the integer day-of-month (1..31) from a YYYY-MM-DD string without timezone math.
 */
export function getDayNumber(date: string): number {
  const parts = date.split("-");
  if (parts.length !== 3) return 0;
  return Number.parseInt(parts[2] ?? "0", 10);
}

/**
 * Formats a YYYY-MM-DD string as "October 12, 2026" using plain string parsing.
 */
export function formatFullDate(date: string): string {
  const match = DATE_PATTERN.exec(date);
  if (!match) {
    return date;
  }
  const year = Number(match[1]);
  const monthIndex = Number(match[2]) - 1;
  const day = Number.parseInt(match[3] ?? "1", 10);
  return `${MONTH_NAMES[monthIndex]} ${day}, ${year}`;
}

/**
 * Formats hours cleanly (e.g., 17.5 -> "17.5 hrs", 18 -> "18 hrs", 1 -> "1 hr").
 */
export function formatWearHours(hours: number): string {
  const rounded = Number.isInteger(hours)
    ? String(hours)
    : String(Number(hours.toFixed(1)));
  return `${rounded} ${hours === 1 ? "hr" : "hrs"}`;
}

/**
 * Formats sync count cleanly (e.g., 1 -> "1 sync", 2 -> "2 syncs").
 */
export function formatSyncCount(count: number): string {
  return `${count} ${count === 1 ? "sync" : "syncs"}`;
}

/**
 * Builds a descriptive screen-reader aria-label for a calendar day cell.
 */
export function formatDayAriaLabel(
  day: DayCompliance,
  isToday: boolean,
  outsideMonth: boolean,
): string {
  const fullDate = formatFullDate(day.date);
  const prefixes: string[] = [fullDate];
  if (isToday) {
    prefixes.push("(Today)");
  }
  if (outsideMonth) {
    prefixes.push("(Outside current month)");
  }
  const header = prefixes.join(" ");

  switch (day.state) {
    case "MET":
      return `${header}: Compliance met. Watch wear met (${formatWearHours(day.wear.hours)}), Watch sync met (${formatSyncCount(day.sync.count)}).`;
    case "UNMET":
      return `${header}: Compliance unmet. Watch wear ${day.wear.met ? "met" : "unmet"} (${formatWearHours(day.wear.hours)}), Watch sync ${day.sync.met ? "met" : "unmet"} (${formatSyncCount(day.sync.count)}).`;
    case "NO_ACTIVITY":
      return `${header}: No watch activity.`;
    case "WAITING_TO_SYNC":
      return `${header}: Waiting to sync (${formatWearHours(day.wear.hours)} recorded, 0 syncs).`;
    case "FUTURE":
      return `${header}: Future date.`;
  }
}
