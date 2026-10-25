import type { SVGProps } from "react";
import { cn } from "@/lib/utils";

/**
 * Smartwatch outline icon representing "Watch wear" (matches wireframe).
 */
export function WatchWearIcon({
  className,
  ...props
}: SVGProps<SVGSVGElement>) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.9}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={cn("size-5 shrink-0", className)}
      {...props}
    >
      {/* Top & bottom watch straps */}
      <path d="M9 2.5h6l.6 3.5H8.4L9 2.5Z" />
      <path d="M8.4 18h7.2L15 21.5H9L8.4 18Z" />
      {/* Watch case */}
      <rect x="6" y="6" width="12" height="12" rx="3" />
    </svg>
  );
}

/**
 * Smartwatch outline with circular sync badge representing "Watch sync" (matches wireframe).
 */
export function WatchSyncIcon({
  className,
  ...props
}: SVGProps<SVGSVGElement>) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={cn("size-5 shrink-0", className)}
      {...props}
    >
      {/* Top & bottom watch straps */}
      <path d="M8.5 2.5h5.5l.5 3.2H8l.5-3.2Z" />
      <path d="M8 18.3h4.2l-.4 3.2H8.5L8 18.3Z" />
      {/* Watch case */}
      <path d="M16.5 11.2V8.8A2.8 2.8 0 0 0 13.7 6H8.8A2.8 2.8 0 0 0 6 8.8v6.4A2.8 2.8 0 0 0 8.8 18h2.4" />
      {/* Sync badge circle + arrows in bottom-right */}
      <circle cx="16.8" cy="16.8" r="4.6" fill="currentColor" stroke="none" />
      <path
        d="M15.1 16.5a1.8 1.8 0 0 1 3.1-.8m.3 1.4a1.8 1.8 0 0 1-3.1.8"
        stroke="#FFFFFF"
        strokeWidth={1.4}
      />
      <path
        d="M18.3 14.6v1.2h-1.2M15.3 19v-1.2h1.2"
        stroke="#FFFFFF"
        strokeWidth={1.3}
      />
    </svg>
  );
}

/**
 * Checkmark icon for MET day state (top-right corner of MET cells & Legend).
 */
export function MetCheckIcon({ className, ...props }: SVGProps<SVGSVGElement>) {
  return (
    <svg
      viewBox="0 0 20 20"
      fill="none"
      stroke="currentColor"
      strokeWidth={2.3}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={cn("size-4 shrink-0", className)}
      {...props}
    >
      <path d="M4.5 10.5 8.2 14.2 15.8 6.2" />
    </svg>
  );
}

/**
 * Exclamation icon for UNMET day state (top-right corner of UNMET cells & Legend).
 */
export function UnmetExclamationIcon({
  className,
  ...props
}: SVGProps<SVGSVGElement>) {
  return (
    <svg
      viewBox="0 0 20 20"
      fill="none"
      stroke="currentColor"
      strokeWidth={2.4}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={cn("size-4 shrink-0", className)}
      {...props}
    >
      <path d="M10 4.5v6.5" />
      <circle cx="10" cy="15" r="1.25" fill="currentColor" stroke="none" />
    </svg>
  );
}
