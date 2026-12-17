import { useMutation, useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Check, ChevronLeft, ChevronRight } from "lucide-react";
import { useId, useState } from "react";

import { saveError } from "@/api/client";
import { useApi } from "@/api/context";
import { settingsQuery, updateSettings, type SettingsChange } from "@/api/entries";
import { CurrencySheet } from "@/components/currency-picker";
import { EntrySheet } from "@/components/entry-sheet";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";

export function SettingsScreen() {
  const api = useApi();
  const queryClient = useQueryClient();
  const { data: settings } = useSuspenseQuery(settingsQuery(api));
  const [sheet, setSheet] = useState<"currency" | "timeZone">();

  const change = useMutation({
    mutationFn: (body: SettingsChange) => updateSettings(api, body),
    onSuccess: async (saved) => {
      const { queryKey } = settingsQuery(api);
      // A refetch that began before the save would bring the old settings back.
      await queryClient.cancelQueries({ queryKey });
      queryClient.setQueryData(queryKey, saved);
    },
    // The sheet covers the app until the answer, so no entry is started with the old settings.
    onSettled: close,
  });

  function close() {
    setSheet(undefined);
  }

  // The first pick wins, so two saves never overlap.
  function save(body: SettingsChange) {
    if (!change.isPending) change.mutate(body);
  }

  return (
    <section className="flex flex-col gap-6 md:max-w-2xl">
      <header className="flex flex-col items-start gap-1">
        <Link to="/more" className="text-primary -ml-1 flex h-11 items-center gap-0.5 text-sm font-medium">
          <ChevronLeft className="size-5" aria-hidden />
          More
        </Link>
        <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>
      </header>

      <ul className="border-t">
        <SettingRow
          name="Primary currency"
          value={settings.primaryCurrency}
          hint="New entries start in it, and totals are shown in it unless you choose another currency for them. Recorded entries stay as they are."
          onClick={() => {
            setSheet("currency");
          }}
        />
        <SettingRow
          name="Time zone"
          value={timeZoneLabel(settings.timeZone)}
          hint="Decides which day is today. The time zone of this device is not used."
          onClick={() => {
            setSheet("timeZone");
          }}
        />
      </ul>

      {change.error && (
        <p role="alert" className="text-destructive text-sm">
          {saveError(change.error)}
        </p>
      )}

      <CurrencySheet
        title="Primary currency"
        open={sheet === "currency"}
        primaryCurrency={settings.primaryCurrency}
        selected={settings.primaryCurrency}
        onPick={(primaryCurrency) => {
          save({ primaryCurrency });
        }}
        onClose={close}
      />
      <EntrySheet title="Time zone" open={sheet === "timeZone"} onClose={close}>
        <TimeZoneList
          selected={settings.timeZone}
          onPick={(timeZone) => {
            save({ timeZone });
          }}
        />
      </EntrySheet>
    </section>
  );
}

function SettingRow({ name, value, hint, onClick }: { name: string; value: string; hint: string; onClick: () => void }) {
  const hintId = useId();
  return (
    <li className="border-b pb-3">
      <button
        type="button"
        aria-describedby={hintId}
        onClick={onClick}
        className="flex min-h-12 w-full items-center gap-3 text-left"
      >
        <span className="font-medium">{name}</span>
        <span className="text-muted-foreground ml-auto min-w-0 truncate">{value}</span>
        <ChevronRight className="text-muted-foreground size-5 shrink-0" aria-hidden />
      </button>
      <p id={hintId} className="text-muted-foreground text-sm">
        {hint}
      </p>
    </li>
  );
}

function timeZoneLabel(timeZone: string) {
  return timeZone.replaceAll("_", " ");
}

function TimeZoneList({ selected, onPick }: { selected: string; onPick: (timeZone: string) => void }) {
  const [typed, setTyped] = useState("");
  const name = typed.trim();
  // A browser may list the current zone under another name, and Chromium leaves UTC out.
  const zones = [...new Set([selected, ...Intl.supportedValuesOf("timeZone"), "UTC"])].filter((zone) =>
    timeZoneLabel(zone).toLowerCase().includes(timeZoneLabel(name).toLowerCase()),
  );

  return (
    // As tall as a long list, so the search box stays put while typing narrows it.
    <div className="min-h-[60vh]">
      <div className="bg-background sticky top-0 px-4 pt-1 pb-2">
        <Input
          type="search"
          aria-label="Search time zones"
          autoComplete="off"
          enterKeyHint="search"
          placeholder="Search"
          className="h-11"
          value={typed}
          onChange={(event) => {
            setTyped(event.target.value);
          }}
        />
      </div>
      {zones.length === 0 && <p className="text-muted-foreground px-4 text-sm">No time zone matches “{name}”.</p>}
      <ul aria-label="Time zones">
        {zones.map((zone) => (
          <li key={zone}>
            <button
              type="button"
              aria-pressed={zone === selected}
              onClick={() => {
                onPick(zone);
              }}
              className={cn(
                "flex h-12 w-full items-center justify-between border-b px-4 text-left",
                zone === selected && "text-primary font-semibold",
              )}
            >
              {timeZoneLabel(zone)}
              {zone === selected && <Check className="size-4" aria-hidden />}
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}
