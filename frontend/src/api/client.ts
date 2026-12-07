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

/** Builds the same-origin headless login URL preserving the current relative route. */
export function buildLoginUrl(returnTo: string): string {
  const safePath =
    returnTo.startsWith("/") && !returnTo.startsWith("//") ? returnTo : "/";
  return `/login?return_to=${encodeURIComponent(safePath)}`;
}

export interface AuthPermissions {
  canSwitchParticipants: boolean;
}

export interface AuthSession {
  authEnabled: boolean;
  authenticated: boolean;
  subject?: string;
  role?: string;
  permissions: AuthPermissions;
}

export const OPEN_AUTH_SESSION: AuthSession = {
  authEnabled: false,
  authenticated: false,
  permissions: { canSwitchParticipants: true },
};

/** Queries GET /api/auth/me to discover authenticated Kratos session and Ory Keto UI capability hints. */
export async function fetchAuthMe(signal?: AbortSignal): Promise<AuthSession> {
  const response = await globalThis.fetch(`${defaultOrigin}/api/auth/me`, {
    method: "GET",
    credentials: "include",
    signal,
  });

  // 404 means auth is disabled (default unauthenticated README mode).
  if (response.status === 404) {
    return OPEN_AUTH_SESSION;
  }

  if (response.status === 401 || !response.ok) {
    return {
      authEnabled: true,
      authenticated: false,
      permissions: { canSwitchParticipants: false },
    };
  }

  const data = (await response.json()) as {
    authenticated?: boolean;
    subject?: string;
    role?: string;
    permissions?: Partial<AuthPermissions>;
  };

  return {
    authEnabled: true,
    authenticated: Boolean(data.authenticated),
    subject: data.subject,
    role: data.role,
    permissions: {
      canSwitchParticipants: Boolean(data.permissions?.canSwitchParticipants),
    },
  };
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
