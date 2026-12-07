import { ArrowLeft, LogOut } from "lucide-react";
import type { ParticipantSummary } from "@/api/client";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

export interface ParticipantHeaderProps {
  participantId: string;
  site?: string;
  participants: ParticipantSummary[];
  onSelectParticipant: (participantId: string) => void;
  canSwitchParticipants?: boolean;
  authenticated?: boolean;
  role?: string;
  onLogout?: () => void;
}

export function ParticipantHeader({
  participantId,
  site,
  participants,
  onSelectParticipant,
  canSwitchParticipants = true,
  authenticated = false,
  role,
  onLogout,
}: ParticipantHeaderProps) {
  const knownIds = new Set(participants.map((p) => p.participantId));
  const isKnownParticipant = knownIds.has(participantId);
  const showSwitcher = canSwitchParticipants && participants.length > 0;
  // Base UI's SelectValue renders the raw value unless `items` maps it to a label.
  const items = participants.map((p) => ({
    value: p.participantId,
    label: `${p.participantId} — ${p.site}`,
  }));

  return (
    <header className="w-full border-b border-[#E5E5E3] bg-[#F3F3F1]">
      <div className="mx-auto flex max-w-[1280px] flex-wrap items-center justify-between gap-4 px-6 py-5 sm:px-10">
        <div className="flex items-start gap-3">
          {canSwitchParticipants && (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label="Back to study participants"
              className="mt-0.5 text-[#1F2937] hover:bg-black/5"
              onClick={() => {
                const defaultTarget = participants[0]?.participantId ?? "A1001";
                if (participantId !== defaultTarget) {
                  onSelectParticipant(defaultTarget);
                }
              }}
            >
              <ArrowLeft className="size-5" />
            </Button>
          )}
          <div className="flex flex-col gap-0.5">
            <h1 className="text-xl font-bold tracking-tight text-[#1F2937]">
              Participant {participantId}
            </h1>
            {site ? (
              <p className="text-sm text-[#4B5563]">Site: {site}</p>
            ) : (
              <p className="text-sm text-[#6B7280]">Study: alpha</p>
            )}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          {showSwitcher && (
            <div className="flex items-center gap-2.5">
              <span
                id="participant-switcher-label"
                className="text-xs font-medium uppercase tracking-wider text-[#6B7280]"
              >
                Switch participant
              </span>
              <Select
                items={items}
                value={isKnownParticipant ? participantId : null}
                onValueChange={(value) => {
                  if (value && value !== participantId) {
                    onSelectParticipant(value);
                  }
                }}
              >
                <SelectTrigger
                  aria-labelledby="participant-switcher-label"
                  className="w-[210px] border-[#D1D5DB] bg-white text-sm text-[#1F2937]"
                >
                  <SelectValue placeholder={`Participant ${participantId}`} />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    <SelectLabel>Study Alpha Participants</SelectLabel>
                    {items.map((item) => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
          )}

          {authenticated && (
            <div className="flex items-center gap-2">
              {role && (
                <span className="inline-flex items-center rounded-full border border-[#D1D5DB] bg-white px-2.5 py-0.5 text-xs font-medium capitalize text-[#374151]">
                  {role}
                </span>
              )}
              {onLogout && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={onLogout}
                  className="gap-1.5 border-[#D1D5DB] bg-white text-[#1F2937] hover:bg-black/5"
                >
                  <LogOut className="size-3.5" />
                  Sign out
                </Button>
              )}
            </div>
          )}
        </div>
      </div>
    </header>
  );
}
