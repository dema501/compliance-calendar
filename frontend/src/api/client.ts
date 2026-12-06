import createClient from "openapi-fetch";
import type { components, paths } from "./schema.gen";

export type DayState = components["schemas"]["DayState"];
export type WearStatus = components["schemas"]["WearStatus"];
export type SyncStatus = components["schemas"]["SyncStatus"];
export type DayCompliance = components["schemas"]["DayCompliance"];
export type CalendarResponse = components["schemas"]["CalendarResponse"];
export type ParticipantSummary = components["schemas"]["ParticipantSummary"];
export type ParticipantListResponse =
  components["schemas"]["ParticipantListResponse"];
export type ErrorResponse = components["schemas"]["ErrorResponse"];

export const DEFAULT_AS_OF = "2026-10-21";
export const DEFAULT_STUDY_ID = "alpha";

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

export const STUDIES_BASE_PATH = "/api/studies";

const defaultOrigin =
  typeof window !== "undefined" &&
  window.location?.origin &&
  window.location.origin !== "null"
    ? window.location.origin
    : "http://localhost:3000";

export const apiClient = createClient<paths>({
  baseUrl: `${defaultOrigin}${STUDIES_BASE_PATH}`,
  credentials: "include",
  fetch: (request) => globalThis.fetch(request),
});

/** Builds the same-origin Go BFF login URL preserving the current relative route. */
export function buildLoginUrl(returnTo: string): string {
  const safePath =
    returnTo.startsWith("/") && !returnTo.startsWith("//") ? returnTo : "/";
  return `/auth/login?return_to=${encodeURIComponent(safePath)}`;
}

/** Ends the HttpOnly BFF session via same-origin POST /auth/logout. */
export async function logoutSession(): Promise<void> {
  await globalThis.fetch(`${defaultOrigin}/auth/logout`, {
    method: "POST",
    credentials: "include",
  });
}

export interface CalendarFetchResult {
  data: CalendarResponse;
  asOf: string;
}

export async function fetchParticipantCalendar(
  participantId: string,
  month: string,
  signal?: AbortSignal,
  studyId: string = DEFAULT_STUDY_ID,
): Promise<CalendarFetchResult> {
  const { data, error, response } = await apiClient.GET(
    "/{studyId}/participants/{participantId}/calendar",
    {
      params: {
        path: { studyId, participantId },
        query: { month },
      },
      signal,
    },
  );

  if (error || !data) {
    const errPayload = error as ErrorResponse | undefined;
    throw new ApiError(
      response.status,
      errPayload?.code ?? "API_ERROR",
      errPayload?.error ?? `Request failed with status ${response.status}`,
    );
  }

  const headerAsOf = response.headers.get("X-As-Of")?.trim();
  return {
    data,
    asOf: headerAsOf && headerAsOf.length > 0 ? headerAsOf : DEFAULT_AS_OF,
  };
}

export async function fetchParticipants(
  signal?: AbortSignal,
  studyId: string = DEFAULT_STUDY_ID,
): Promise<ParticipantListResponse> {
  const { data, error, response } = await apiClient.GET(
    "/{studyId}/participants",
    {
      params: {
        path: { studyId },
      },
      signal,
    },
  );

  if (error || !data) {
    const errPayload = error as ErrorResponse | undefined;
    throw new ApiError(
      response.status,
      errPayload?.code ?? "API_ERROR",
      errPayload?.error ?? `Request failed with status ${response.status}`,
    );
  }

  return data;
}
