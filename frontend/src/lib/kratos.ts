import { Configuration, FrontendApi, ResponseError } from "@ory/client-fetch";

const defaultOrigin =
  typeof window !== "undefined" &&
  window.location?.origin &&
  window.location.origin !== "null"
    ? window.location.origin
    : "http://localhost:3000";

export const kratos = new FrontendApi(
  new Configuration({
    basePath: defaultOrigin,
    credentials: "include",
    // Kratos returns 303 HTML redirect on /self-service/*/browser unless Accept: application/json is sent.
    headers: {
      Accept: "application/json",
    },
  }),
);

export type FlowErrorOutcome<TFlow> =
  | { kind: "updated_flow"; flow: TFlow }
  | { kind: "reinitialize" }
  | { kind: "redirect"; url: string }
  | { kind: "message"; message: string };

/**
 * Classifies Ory Kratos self-service flow errors (adapted from metl-webapp's handleFormSubmitError):
 * - 400: returns the updated flow containing inline ui.messages / node.messages
 * - 404 / 410 / 403 (CSRF): signals caller to re-initialize a fresh flow
 * - 422: follows browser_location_change_required redirect
 */
export async function handleKratosFlowError<TFlow>(
  err: unknown,
): Promise<FlowErrorOutcome<TFlow>> {
  if (!(err instanceof ResponseError)) {
    return {
      kind: "message",
      message:
        err instanceof Error ? err.message : "Authentication request failed",
    };
  }

  const status = err.response.status;
  if (status === 404 || status === 410 || status === 403) {
    return { kind: "reinitialize" };
  }

  let body: Record<string, unknown> | null = null;
  try {
    body = (await err.response.json()) as Record<string, unknown>;
  } catch {
    body = null;
  }

  if (status === 422 && body && typeof body.redirect_browser_to === "string") {
    return { kind: "redirect", url: body.redirect_browser_to };
  }

  if (
    status === 400 &&
    body &&
    typeof body.ui === "object" &&
    body.ui !== null
  ) {
    return { kind: "updated_flow", flow: body as unknown as TFlow };
  }

  const nestedErr = body?.error as
    { reason?: string; message?: string } | undefined;
  return {
    kind: "message",
    message:
      nestedErr?.reason ||
      nestedErr?.message ||
      `Request failed with status ${status}`,
  };
}

export function sanitizeReturnTo(raw: string | null | undefined): string {
  if (
    !raw ||
    !raw.startsWith("/") ||
    raw.startsWith("//") ||
    raw.includes("\\")
  ) {
    return "/participants/A1001";
  }
  return raw;
}
