import { AlertCircle, CalendarOff, Lock, RefreshCw, UserX } from "lucide-react";
import { useEffect, useState } from "react";
import {
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router";
import {
  ApiError,
  type AuthSession,
  buildLoginUrl,
  type CalendarResponse,
  DEFAULT_AS_OF,
  fetchAuthMe,
  fetchParticipantCalendar,
  fetchParticipants,
  logoutSession,
  OPEN_AUTH_SESSION,
  type ParticipantSummary,
} from "@/api/client";
import { CalendarGrid } from "@/components/calendar/CalendarGrid";
import { CalendarLegend } from "@/components/calendar/CalendarLegend";
import { CalendarSkeleton } from "@/components/calendar/CalendarSkeleton";
import { MonthNavigator } from "@/components/calendar/MonthNavigator";
import { ParticipantHeader } from "@/components/calendar/ParticipantHeader";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button, buttonVariants } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { formatMonthTitle, monthFromDate } from "@/lib/calendar";

export function ParticipantCalendarPage() {
  const { participantId = "A1001" } = useParams<{ participantId: string }>();
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const navigate = useNavigate();

  const [asOf, setAsOf] = useState<string>(DEFAULT_AS_OF);
  const [authSession, setAuthSession] =
    useState<AuthSession>(OPEN_AUTH_SESSION);
  const [participants, setParticipants] = useState<ParticipantSummary[]>([]);
  const [calendar, setCalendar] = useState<CalendarResponse | null>(null);
  const [isLoading, setIsLoading] = useState<boolean>(true);
  const [error, setError] = useState<ApiError | Error | null>(null);
  const [reloadCounter, setReloadCounter] = useState<number>(0);

  const monthParam = searchParams.get("month");
  const selectedMonth =
    monthParam !== null && monthParam.trim().length > 0
      ? monthParam.trim()
      : monthFromDate(asOf);

  // Keep page <title> synchronized with current participant and month
  useEffect(() => {
    document.title = `Participant ${participantId} — ${formatMonthTitle(selectedMonth)} | Compliance Calendar`;
  }, [participantId, selectedMonth]);

  // Discover authenticated session & UI capability hints from GET /auth/me
  useEffect(() => {
    const controller = new AbortController();
    fetchAuthMe(controller.signal)
      .then((session) => {
        if (!controller.signal.aborted) {
          setAuthSession(session);
        }
      })
      .catch(() => {
        // Non-fatal: fall back to open session defaults if /auth/me is unreachable
      });

    return () => {
      controller.abort();
    };
  }, [reloadCounter]);

  // Load participant directory once for the header switcher and server asOf
  useEffect(() => {
    const controller = new AbortController();
    fetchParticipants(controller.signal)
      .then((res) => {
        if (!controller.signal.aborted) {
          setParticipants(res.participants);
          if (res.asOf) {
            setAsOf(res.asOf);
          }
        }
      })
      .catch(() => {
        // Non-fatal: calendar endpoint remains primary source of truth
      });

    return () => {
      controller.abort();
    };
  }, []);

  // Fetch participant calendar for (participantId, selectedMonth) with AbortController
  useEffect(() => {
    const controller = new AbortController();
    setIsLoading(true);
    setError(null);

    fetchParticipantCalendar(participantId, selectedMonth, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        setCalendar(result.data);
        setAsOf(result.asOf);
        setIsLoading(false);
      })
      .catch((err: unknown) => {
        if (
          controller.signal.aborted ||
          (err instanceof DOMException && err.name === "AbortError") ||
          (err instanceof Error && err.name === "AbortError")
        ) {
          return;
        }
        setCalendar(null);
        setError(
          err instanceof Error
            ? err
            : new Error("Failed to load compliance calendar"),
        );
        setIsLoading(false);
      });

    return () => {
      controller.abort();
    };
  }, [participantId, selectedMonth, reloadCounter]);

  const handleMonthChange = (nextMonth: string) => {
    setSearchParams({ month: nextMonth });
  };

  const handleSelectParticipant = (nextParticipantId: string) => {
    const query = searchParams.toString();
    navigate(
      `/participants/${encodeURIComponent(nextParticipantId)}${query ? `?${query}` : ""}`,
    );
  };

  const handleLogout = () => {
    logoutSession()
      .catch(() => {
        // Ignore network errors and refresh auth state
      })
      .finally(() => {
        setAuthSession({
          authEnabled: true,
          authenticated: false,
          permissions: { canSwitchParticipants: false },
        });
        setParticipants([]);
        setCalendar(null);
        setReloadCounter((count) => count + 1);
      });
  };

  const isUnauthorized =
    error instanceof ApiError &&
    (error.status === 401 || error.code === "UNAUTHORIZED");

  const isNotFound =
    error instanceof ApiError &&
    (error.status === 404 || error.code === "PARTICIPANT_NOT_FOUND");

  const loginUrl = buildLoginUrl(`${location.pathname}${location.search}`);

  const knownParticipantSite =
    calendar?.site ??
    participants.find((p) => p.participantId === participantId)?.site;

  return (
    <div className="min-h-screen bg-white text-[#1F2937]">
      <ParticipantHeader
        participantId={participantId}
        site={knownParticipantSite}
        participants={participants}
        onSelectParticipant={handleSelectParticipant}
        canSwitchParticipants={authSession.permissions.canSwitchParticipants}
        authenticated={authSession.authenticated}
        role={authSession.role}
        onLogout={handleLogout}
      />

      <main className="mx-auto flex max-w-[1280px] flex-col gap-5 px-6 py-7 sm:px-10">
        {/* Month Navigation + Legend Bar */}
        <div className="flex flex-wrap items-center justify-between gap-4">
          <MonthNavigator
            month={selectedMonth}
            asOf={asOf}
            onMonthChange={handleMonthChange}
          />
          <CalendarLegend />
        </div>

        {/* Loading State */}
        {isLoading && <CalendarSkeleton />}

        {/* 401 Sign In Required State (Go BFF HttpOnly Cookie Auth) */}
        {!isLoading && isUnauthorized && (
          <Card className="mx-auto my-6 w-full max-w-lg border-[#E5E7EB]">
            <CardHeader>
              <div className="flex items-center gap-2.5 text-[#1F2937]">
                <Lock className="size-5 shrink-0" />
                <CardTitle>Sign in required</CardTitle>
              </div>
              <CardDescription>
                Your clinical coordinator session is missing or has expired.
              </CardDescription>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-[#4B5563]">
                Sign in with your study identity provider to view participant
                compliance calendars.
              </p>
            </CardContent>
            <CardFooter className="flex items-center justify-end gap-2">
              <a
                href={loginUrl}
                className={buttonVariants({ variant: "default" })}
              >
                Sign in
              </a>
            </CardFooter>
          </Card>
        )}

        {/* 404 Participant Not Found State */}
        {!isLoading && isNotFound && (
          <Card className="mx-auto my-6 w-full max-w-lg border-[#E5E7EB]">
            <CardHeader>
              <div className="flex items-center gap-2.5 text-[#991B1B]">
                <UserX className="size-5 shrink-0" />
                <CardTitle>Participant not found</CardTitle>
              </div>
              <CardDescription>
                We could not find a study participant with ID{" "}
                <span className="font-mono font-semibold text-[#1F2937]">
                  {participantId}
                </span>{" "}
                in study{" "}
                <span className="font-mono font-semibold text-[#1F2937]">
                  alpha
                </span>
                .
              </CardDescription>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-[#4B5563]">
                {error instanceof ApiError
                  ? error.message
                  : `Participant "${participantId}" does not exist in the study roster.`}
              </p>
            </CardContent>
            <CardFooter className="flex items-center justify-end gap-2">
              <Button
                type="button"
                variant="default"
                onClick={() => handleSelectParticipant("A1001")}
              >
                Go to Participant A1001
              </Button>
            </CardFooter>
          </Card>
        )}

        {/* Generic / 400 Invalid Month Error State */}
        {!isLoading && error && !isNotFound && !isUnauthorized && (
          <Alert variant="destructive" className="my-4">
            <AlertCircle className="size-4" />
            <AlertTitle>Unable to load compliance calendar</AlertTitle>
            <AlertDescription className="flex flex-col gap-3 pt-1">
              <p>{error.message}</p>
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => handleMonthChange(monthFromDate(asOf))}
                >
                  Reset to {formatMonthTitle(monthFromDate(asOf))}
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setReloadCounter((c) => c + 1)}
                >
                  <RefreshCw data-icon="inline-start" />
                  Retry
                </Button>
              </div>
            </AlertDescription>
          </Alert>
        )}

        {/* Empty State (when API returns 0 days) */}
        {!isLoading && !error && calendar && calendar.days.length === 0 && (
          <Card className="mx-auto my-6 w-full max-w-lg border-[#E5E7EB]">
            <CardHeader>
              <div className="flex items-center gap-2.5 text-[#4B5563]">
                <CalendarOff className="size-5 shrink-0" />
                <CardTitle>No calendar days available</CardTitle>
              </div>
              <CardDescription>
                No daily compliance grid could be generated for{" "}
                {formatMonthTitle(selectedMonth)}.
              </CardDescription>
            </CardHeader>
          </Card>
        )}

        {/* Calendar Grid */}
        {!isLoading && !error && calendar && calendar.days.length > 0 && (
          <CalendarGrid
            days={calendar.days}
            month={calendar.month}
            asOf={asOf}
          />
        )}
      </main>
    </div>
  );
}
