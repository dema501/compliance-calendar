import { afterEach, beforeEach, describe, expect, it } from "bun:test";
import { Window } from "happy-dom";
import { cleanup, fireEvent, render } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import type { DayCompliance } from "@/api/client";
import { CalendarGrid } from "@/components/calendar/CalendarGrid";
import { MonthNavigator } from "@/components/calendar/MonthNavigator";
import { ParticipantHeader } from "@/components/calendar/ParticipantHeader";
import {
  formatDayAriaLabel,
  formatFullDate,
  formatMonthTitle,
  getDayNumber,
  isNextMonthDisabled,
  isOutsideMonth,
  isValidMonth,
  monthFromDate,
  shiftMonth,
} from "@/lib/calendar";
import { ParticipantCalendarPage } from "@/pages/ParticipantCalendarPage";

// Register happy-dom globals for @testing-library/react in Bun test runner
const happyWindow = new Window({ url: "http://localhost:3000/" });
Object.assign(globalThis, {
  window: happyWindow,
  document: happyWindow.document,
  navigator: happyWindow.navigator,
  HTMLElement: happyWindow.HTMLElement,
  HTMLFormElement: happyWindow.HTMLFormElement,
  HTMLButtonElement: happyWindow.HTMLButtonElement,
  HTMLInputElement: happyWindow.HTMLInputElement,
  HTMLSelectElement: happyWindow.HTMLSelectElement,
  SVGElement: happyWindow.SVGElement,
  Element: happyWindow.Element,
  Node: happyWindow.Node,
  Text: happyWindow.Text,
  Comment: happyWindow.Comment,
  DocumentFragment: happyWindow.DocumentFragment,
  Event: happyWindow.Event,
  CustomEvent: happyWindow.CustomEvent,
  MouseEvent: happyWindow.MouseEvent,
  KeyboardEvent: happyWindow.KeyboardEvent,
  FocusEvent: happyWindow.FocusEvent,
  MutationObserver: happyWindow.MutationObserver,
  ResizeObserver: happyWindow.ResizeObserver,
  getComputedStyle: happyWindow.getComputedStyle.bind(happyWindow),
  requestAnimationFrame: happyWindow.requestAnimationFrame.bind(happyWindow),
  cancelAnimationFrame: happyWindow.cancelAnimationFrame.bind(happyWindow),
});

afterEach(() => {
  cleanup();
});

describe("calendar plain-date helpers", () => {
  it("validates YYYY-MM strings strictly", () => {
    expect(isValidMonth("2026-10")).toBe(true);
    expect(isValidMonth("2026-01")).toBe(true);
    expect(isValidMonth("2026-12")).toBe(true);
    expect(isValidMonth("2026-00")).toBe(false);
    expect(isValidMonth("2026-13")).toBe(false);
    expect(isValidMonth("2026-1")).toBe(false);
    expect(isValidMonth("october")).toBe(false);
  });

  it("shifts months across year boundaries without timezone drift", () => {
    expect(shiftMonth("2026-10", -1)).toBe("2026-09");
    expect(shiftMonth("2026-10", 1)).toBe("2026-11");
    expect(shiftMonth("2026-01", -1)).toBe("2025-12");
    expect(shiftMonth("2026-12", 1)).toBe("2027-01");
  });

  it("formats month titles and full dates from plain strings", () => {
    expect(formatMonthTitle("2026-10")).toBe("October 2026");
    expect(formatMonthTitle("2026-01")).toBe("January 2026");
    expect(formatFullDate("2026-10-21")).toBe("October 21, 2026");
    expect(getDayNumber("2026-09-05")).toBe(5);
    expect(monthFromDate("2026-10-21")).toBe("2026-10");
  });

  it("disables Next month once displayed month contains or exceeds asOf", () => {
    const asOf = "2026-10-21";
    expect(isNextMonthDisabled("2026-09", asOf)).toBe(false);
    expect(isNextMonthDisabled("2026-10", asOf)).toBe(true);
    expect(isNextMonthDisabled("2026-11", asOf)).toBe(true);
  });

  it("detects outside-month dates and builds accessible aria-labels", () => {
    expect(isOutsideMonth("2026-09-27", "2026-10")).toBe(true);
    expect(isOutsideMonth("2026-10-01", "2026-10")).toBe(false);

    const unmetDay: DayCompliance = {
      date: "2026-10-12",
      state: "UNMET",
      wear: { hours: 10, met: false },
      sync: { count: 1, met: true },
    };
    const label = formatDayAriaLabel(unmetDay, false, false);
    expect(label).toContain("October 12, 2026: Compliance unmet.");
    expect(label).toContain("Watch wear unmet (10 hrs)");
    expect(label).toContain("Watch sync met (1 sync)");
  });
});

describe("MonthNavigator component", () => {
  it("disables the Next button when on the month containing asOf and enables it on prior months", () => {
    const navigated: string[] = [];
    const { getByRole, rerender } = render(
      <MonthNavigator
        month="2026-10"
        asOf="2026-10-21"
        onMonthChange={(m) => navigated.push(m)}
      />,
    );

    const prevBtn = getByRole("button", {
      name: /Previous month/i,
    }) as HTMLButtonElement;
    const nextBtn = getByRole("button", {
      name: /Next month/i,
    }) as HTMLButtonElement;

    expect(prevBtn.disabled).toBe(false);
    expect(nextBtn.disabled).toBe(true);

    fireEvent.click(prevBtn);
    expect(navigated).toEqual(["2026-09"]);

    rerender(
      <MonthNavigator
        month="2026-09"
        asOf="2026-10-21"
        onMonthChange={(m) => navigated.push(m)}
      />,
    );
    const nextBtnInSep = getByRole("button", {
      name: /Next month/i,
    }) as HTMLButtonElement;
    expect(nextBtnInSep.disabled).toBe(false);
    fireEvent.click(nextBtnInSep);
    expect(navigated).toEqual(["2026-09", "2026-10"]);
  });
});

describe("CalendarGrid & DayCell states", () => {
  const sampleDays: DayCompliance[] = [
    {
      date: "2026-09-27",
      state: "NO_ACTIVITY",
      wear: { hours: 0, met: false },
      sync: { count: 0, met: false },
    },
    {
      date: "2026-10-12",
      state: "UNMET",
      wear: { hours: 10, met: false },
      sync: { count: 1, met: true },
    },
    {
      date: "2026-10-20",
      state: "MET",
      wear: { hours: 18, met: true },
      sync: { count: 2, met: true },
    },
    {
      date: "2026-10-21",
      state: "WAITING_TO_SYNC",
      wear: { hours: 6.5, met: false },
      sync: { count: 0, met: false },
    },
    {
      date: "2026-10-22",
      state: "FUTURE",
      wear: { hours: 0, met: false },
      sync: { count: 0, met: false },
    },
  ];

  it("renders all 5 day states, both wear & sync indicators on MET/UNMET, today marker, and outside-month styling", () => {
    const { container, getByText } = render(
      <CalendarGrid days={sampleDays} month="2026-10" asOf="2026-10-21" />,
    );

    // NO_ACTIVITY and WAITING_TO_SYNC text pills
    expect(getByText("No watch activity")).toBeTruthy();
    expect(getByText("Waiting to sync")).toBeTruthy();

    // Outside-month cell (2026-09-27)
    const sep27 = container.querySelector('[data-date="2026-09-27"]');
    expect(sep27?.getAttribute("data-outside-month")).toBe("true");

    // Today cell (2026-10-21) has aria-current="date"
    const oct21 = container.querySelector('[data-date="2026-10-21"]');
    expect(oct21?.getAttribute("aria-current")).toBe("date");
    expect(oct21?.getAttribute("data-today")).toBe("true");

    // UNMET cell (2026-10-12) shows both wear (unmet) and sync (met) indicators
    const oct12 = container.querySelector('[data-date="2026-10-12"]');
    expect(oct12?.getAttribute("data-state")).toBe("UNMET");
    const oct12Wear = oct12?.querySelector('[data-indicator="wear"]');
    const oct12Sync = oct12?.querySelector('[data-indicator="sync"]');
    expect(oct12Wear?.getAttribute("data-met")).toBe("false");
    expect(oct12Sync?.getAttribute("data-met")).toBe("true");

    // MET cell (2026-10-20) shows both wear (met) and sync (met) indicators
    const oct20 = container.querySelector('[data-date="2026-10-20"]');
    expect(oct20?.getAttribute("data-state")).toBe("MET");
    expect(
      oct20?.querySelector('[data-indicator="wear"]')?.getAttribute("data-met"),
    ).toBe("true");
    expect(
      oct20?.querySelector('[data-indicator="sync"]')?.getAttribute("data-met"),
    ).toBe("true");

    // FUTURE cell (2026-10-22) has no false compliance indicators
    const oct22 = container.querySelector('[data-date="2026-10-22"]');
    expect(oct22?.getAttribute("data-state")).toBe("FUTURE");
    expect(oct22?.querySelector('[data-indicator="wear"]')).toBeNull();
    expect(oct22?.querySelector('[data-indicator="sync"]')).toBeNull();
  });
});

describe("ParticipantCalendarPage stale-request cancellation & 404 state", () => {
  const originalFetch = globalThis.fetch;

  beforeEach(() => {
    globalThis.fetch = originalFetch;
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
  });

  it("aborts in-flight stale requests when clicking Previous month rapidly", async () => {
    const abortedUrls: string[] = [];

    globalThis.fetch = (async (
      input: RequestInfo | URL,
      init?: RequestInit,
    ) => {
      const url =
        typeof input === "string"
          ? input
          : input instanceof URL
            ? input.href
            : input.url;
      const signal =
        init?.signal ?? (input instanceof Request ? input.signal : undefined);

      if (url.endsWith("/participants")) {
        return new Response(
          JSON.stringify({
            asOf: "2026-10-21",
            participants: [
              {
                participantId: "A1001",
                site: "Site 1",
                deviceId: "watch-1",
                enrolledOn: "2026-09-20",
              },
            ],
          }),
          {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-As-Of": "2026-10-21",
            },
          },
        );
      }

      // Simulate slow response for 2026-10 that gets aborted when navigating to 2026-09
      if (url.includes("month=2026-10")) {
        return await new Promise<Response>((resolve, reject) => {
          signal?.addEventListener("abort", () => {
            abortedUrls.push(url);
            reject(new DOMException("Aborted", "AbortError"));
          });
          setTimeout(() => {
            resolve(
              new Response(
                JSON.stringify({
                  participantId: "A1001",
                  site: "Site 1",
                  month: "2026-10",
                  days: [
                    {
                      date: "2026-10-01",
                      state: "MET",
                      wear: { hours: 18, met: true },
                      sync: { count: 1, met: true },
                    },
                  ],
                }),
                {
                  status: 200,
                  headers: {
                    "Content-Type": "application/json",
                    "X-As-Of": "2026-10-21",
                  },
                },
              ),
            );
          }, 80);
        });
      }

      return new Response(
        JSON.stringify({
          participantId: "A1001",
          site: "Site 1",
          month: "2026-09",
          days: [
            {
              date: "2026-09-20",
              state: "NO_ACTIVITY",
              wear: { hours: 0, met: false },
              sync: { count: 0, met: false },
            },
          ],
        }),
        {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-As-Of": "2026-10-21",
          },
        },
      );
    }) as unknown as typeof fetch;

    const { getByRole, findByText } = render(
      <MemoryRouter initialEntries={["/participants/A1001?month=2026-10"]}>
        <Routes>
          <Route
            path="/participants/:participantId"
            element={<ParticipantCalendarPage />}
          />
        </Routes>
      </MemoryRouter>,
    );

    // Immediately click Previous month while 2026-10 request is still in flight
    const prevBtn = getByRole("button", { name: /Previous month/i });
    fireEvent.click(prevBtn);

    // Verify 2026-10 request was aborted and September 2026 is displayed
    expect(await findByText("September 2026")).toBeTruthy();
    expect(abortedUrls.some((u) => u.includes("month=2026-10"))).toBe(true);
  });

  it("renders a clear Participant not found state on 404", async () => {
    globalThis.fetch = (async () => {
      return new Response(
        JSON.stringify({
          error: 'participant "A9999" not found',
          code: "PARTICIPANT_NOT_FOUND",
        }),
        { status: 404, headers: { "Content-Type": "application/json" } },
      );
    }) as unknown as typeof fetch;

    const { findByText } = render(
      <MemoryRouter initialEntries={["/participants/A9999?month=2026-10"]}>
        <Routes>
          <Route
            path="/participants/:participantId"
            element={<ParticipantCalendarPage />}
          />
        </Routes>
      </MemoryRouter>,
    );

    expect(await findByText("Participant not found")).toBeTruthy();
  });

  it("renders a Sign in required card linking to /auth/login on 401 without Bearer headers", async () => {
    let seenAuthHeader: string | null = null;
    globalThis.fetch = (async (input: RequestInfo | URL) => {
      if (input instanceof Request) {
        seenAuthHeader = input.headers.get("Authorization");
      }
      return new Response(
        JSON.stringify({
          error: "authentication required",
          code: "UNAUTHORIZED",
        }),
        { status: 401, headers: { "Content-Type": "application/json" } },
      );
    }) as unknown as typeof fetch;

    const { findByText, getByRole } = render(
      <MemoryRouter initialEntries={["/participants/A1001?month=2026-10"]}>
        <Routes>
          <Route
            path="/participants/:participantId"
            element={<ParticipantCalendarPage />}
          />
        </Routes>
      </MemoryRouter>,
    );

    expect(await findByText("Sign in required")).toBeTruthy();
    const link = getByRole("link", { name: "Sign in" }) as HTMLAnchorElement;
    expect(link.getAttribute("href")).toBe(
      "/auth/login?return_to=%2Fparticipants%2FA1001%3Fmonth%3D2026-10",
    );
    expect(seenAuthHeader).toBeNull();
  });
});

describe("ParticipantHeader switcher", () => {
  const participants = [
    {
      participantId: "A1001",
      site: "Site 1",
      deviceId: "watch-1",
      enrolledOn: "2026-09-20",
    },
    {
      participantId: "A1002",
      site: "Site 2",
      deviceId: null,
      enrolledOn: "2026-09-21",
    },
  ];

  it("shows the selected participant's label (not the raw id) in the trigger", () => {
    const { container } = render(
      <ParticipantHeader
        participantId="A1002"
        site="Site 2"
        participants={participants}
        onSelectParticipant={() => {}}
      />,
    );
    const value = container.querySelector('[data-slot="select-value"]');
    expect(value?.textContent).toBe("A1002 — Site 2");
  });

  it("falls back to the placeholder for a participant missing from the roster", () => {
    const { container } = render(
      <ParticipantHeader
        participantId="A9999"
        participants={participants}
        onSelectParticipant={() => {}}
      />,
    );
    const value = container.querySelector('[data-slot="select-value"]');
    expect(value?.textContent).toBe("Participant A9999");
  });

  it("hides Switch participant and Back button for participant role and renders role badge + Sign out", () => {
    let loggedOut = false;
    const { queryByText, queryByRole, getByText, getByRole } = render(
      <ParticipantHeader
        participantId="A1001"
        site="Site 1"
        participants={participants}
        onSelectParticipant={() => {}}
        canSwitchParticipants={false}
        authenticated={true}
        role="participant"
        onLogout={() => {
          loggedOut = true;
        }}
      />,
    );

    expect(queryByText("Switch participant")).toBeNull();
    expect(
      queryByRole("button", { name: "Back to study participants" }),
    ).toBeNull();
    expect(getByText("participant")).toBeTruthy();

    fireEvent.click(getByRole("button", { name: "Sign out" }));
    expect(loggedOut).toBe(true);
  });
});
