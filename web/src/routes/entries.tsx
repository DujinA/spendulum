import { useMutation, useQueryClient, useSuspenseInfiniteQuery, useSuspenseQuery } from "@tanstack/react-query";
import { Link, useLocation, useNavigate } from "@tanstack/react-router";
import { ChevronDown, Ellipsis, Repeat2, RotateCw, SlidersHorizontal, Trash2 } from "lucide-react";
import { Fragment, useEffect, useEffectEvent, useId, useRef, useState, type PointerEvent, type MouseEvent } from "react";
import { toast } from "sonner";

import { useApi } from "@/api/context";
import { deleteFailed } from "@/api/client";
import {
  currenciesQuery,
  deleteEntry,
  entriesQuery,
  entriesQueryKey,
  entrySummaryQuery,
  invalidateEntries,
  settingsQuery,
  type Entry,
  type EntryFilter,
  type EntrySummary,
  type Kind,
} from "@/api/entries";
import { CurrencySheet } from "@/components/currency-picker";
import { EntryFilters } from "@/components/entry-filters";
import { ProvisionalMarker } from "@/components/provisional-marker";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { dayLabel, todayIn } from "@/lib/dates";
import { useDisplayCurrency } from "@/lib/display-currency";
import { entryFilter, filterCount, isFiltered, validateEntriesSearch, type EntriesSearch } from "@/lib/entry-search";
import { findCurrency, formatMoney, type Currency } from "@/lib/money";
import { useUndoToasts } from "@/lib/undo-toasts";
import { cn } from "@/lib/utils";

interface Day {
  date: string;
  entries: Entry[];
}

// The API lists newest entry date first, so one pass groups each date's entries together.
function byDay(entries: Entry[]) {
  const days: Day[] = [];
  for (const entry of entries) {
    const last = days.at(-1);
    if (last?.date === entry.entryDate) last.entries.push(entry);
    else days.push({ date: entry.entryDate, entries: [entry] });
  }
  return days;
}

function useWhenVisible(onVisible: () => void, enabled: boolean) {
  const ref = useRef<HTMLDivElement>(null);
  const callback = useEffectEvent(onVisible);

  useEffect(() => {
    const element = ref.current;
    if (!element || !enabled) return;
    const observer = new IntersectionObserver(
      (records) => {
        if (records.some((r) => r.isIntersecting)) callback();
      },
      { rootMargin: "400px" },
    );
    observer.observe(element);
    return () => {
      observer.disconnect();
    };
  }, [enabled]);

  return ref;
}

// The entry leaves the list before the server answers; a failed delete brings it back.
function useDeleteEntry(filter: EntryFilter) {
  const api = useApi();
  const queryClient = useQueryClient();
  const undoToasts = useUndoToasts();

  const listKey = entriesQuery(api, filter).queryKey;

  return useMutation({
    mutationFn: (entry: Entry) => deleteEntry(api, entry.id),
    onMutate: async (entry) => {
      await queryClient.cancelQueries({ queryKey: listKey, exact: true });
      const pages = queryClient.getQueryData(listKey)?.pages ?? [];
      const page = pages.findIndex((p) => p.entries.some((e) => e.id === entry.id));
      const index = pages[page]?.entries.findIndex((e) => e.id === entry.id) ?? -1;
      queryClient.setQueryData(listKey, (data) =>
        data && { ...data, pages: data.pages.map((p) => ({ ...p, entries: p.entries.filter((e) => e.id !== entry.id) })) },
      );
      return { page, index };
    },
    onSuccess: (_, entry) => {
      undoToasts.deleted(entry.id);
    },
    // Puts the row back where it was, since the list may not reload either.
    onError: (_, entry, at) => {
      toast.error(deleteFailed);
      if (!at || at.index < 0) return;
      queryClient.setQueryData(listKey, (data) =>
        data && !data.pages.some((p) => p.entries.some((e) => e.id === entry.id))
          ? { ...data, pages: data.pages.map((p, i) => (i === at.page ? { ...p, entries: p.entries.toSpliced(at.index, 0, entry) } : p)) }
          : data,
      );
    },
    onSettled: () => invalidateEntries(queryClient),
  });
}

interface RowActions {
  openRowId: string | undefined;
  onSwipe: (id: string | undefined) => void;
  onRepeat: (entry: Entry) => void;
  onDelete: (entry: Entry) => void;
}

export function EntriesScreen({ search }: { search: EntriesSearch }) {
  const api = useApi();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { data: settings } = useSuspenseQuery(settingsQuery(api));
  const { data: currencies } = useSuspenseQuery(currenciesQuery(api));
  const today = todayIn(settings.timeZone);
  const { displayCurrency, switchTo, switching } = useDisplayCurrency(settings.primaryCurrency, currencies);
  const filter: EntryFilter = { ...entryFilter(search, today), displayCurrency };
  const filtered = isFiltered(search);
  const entries = useSuspenseInfiniteQuery(entriesQuery(api, filter));
  const remove = useDeleteEntry(filter);
  const [openRowId, setOpenRowId] = useState<string>();
  const [filtersOpen, setFiltersOpen] = useState(false);
  const [showInOpen, setShowInOpen] = useState(false);
  // Clear remounts the search box, so text still waiting to be sent is dropped too.
  const [clears, setClears] = useState(0);
  const actions: RowActions = {
    openRowId,
    onSwipe: setOpenRowId,
    onRepeat: (entry) => {
      void navigate({ to: "/new", search: { repeat: entry.id } });
    },
    onDelete: (entry) => {
      setOpenRowId(undefined);
      remove.mutate(entry);
    },
  };
  // Each change applies to the latest search, so one made while the last is still loading keeps it.
  const update = (change: (latest: EntriesSearch) => EntriesSearch) => {
    void navigate({ to: "/entries", search: change, replace: true });
  };
  // The route's search changes only once the list for it has loaded, so the Filters sheet reads the location to show a change at once.
  const pending = validateEntriesSearch(useLocation({ select: (location) => location.search as Record<string, unknown> }));
  const listed = entries.data.pages.flatMap((page) => page.entries);
  const days = byDay(listed);
  const sentinel = useWhenVisible(() => {
    void entries.fetchNextPage();
  }, entries.hasNextPage && !entries.isFetching && !entries.isFetchNextPageError);
  const count = filterCount(search);

  return (
    <section className="flex flex-col gap-4 md:max-w-2xl">
      <header className="flex items-center gap-2">
        <h1 className="mr-auto text-2xl font-semibold tracking-tight">Entries</h1>
        <Button
          variant="outline"
          className="h-11 px-3"
          aria-busy={switching}
          onClick={() => {
            setShowInOpen(true);
          }}
        >
          Show in {displayCurrency}
          <ChevronDown className="size-4" aria-hidden />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="size-11"
          aria-label="Refresh"
          disabled={entries.isRefetching}
          onClick={() => {
            void queryClient.refetchQueries({ queryKey: entriesQueryKey, type: "active" });
          }}
        >
          <RotateCw className={cn("size-5", entries.isRefetching && "animate-spin")} aria-hidden />
        </Button>
      </header>

      <div className="flex gap-2">
        <SearchBox
          key={clears}
          urlQuery={search.q ?? ""}
          onSearch={(query) => {
            update((prev) => ({ ...prev, q: query || undefined }));
          }}
        />
        <Button
          variant="outline"
          className="h-11 shrink-0"
          onClick={() => {
            setFiltersOpen(true);
          }}
        >
          <SlidersHorizontal className="size-4" aria-hidden />
          Filters
          {count > 0 && (
            <span className="bg-primary text-primary-foreground min-w-5 rounded-full px-1.5 text-xs tabular-nums">
              {count}
            </span>
          )}
        </Button>
      </div>

      {filtered && (
        <SummaryLine
          filter={filter}
          kinds={summaryKinds(search)}
          displayCurrency={findCurrency(currencies, displayCurrency)}
          currencies={currencies}
          onClear={() => {
            setClears((n) => n + 1);
            update(() => ({}));
          }}
        />
      )}

      {days.length === 0 && (
        <p className="text-muted-foreground">{filtered ? "No entries match." : "No entries yet. Tap + to record one."}</p>
      )}

      {days.map((day) => (
        <DaySection
          key={day.date}
          label={dayLabel(day.date, today)}
          entries={day.entries}
          currencies={currencies}
          displayCurrency={displayCurrency}
          actions={actions}
        />
      ))}

      <div ref={sentinel} />
      {entries.isFetchingNextPage && <p className="text-muted-foreground text-center text-sm">Loading more…</p>}
      {entries.isFetchNextPageError && (
        <Button
          variant="outline"
          className="h-11 self-center"
          onClick={() => {
            void entries.fetchNextPage();
          }}
        >
          Could not load more. Try again
        </Button>
      )}

      <CurrencySheet
        title="Show in"
        open={showInOpen}
        primaryCurrency={settings.primaryCurrency}
        selected={displayCurrency}
        onPick={(code) => {
          switchTo(code);
          setShowInOpen(false);
        }}
        onClose={() => {
          setShowInOpen(false);
        }}
      />

      <EntryFilters
        open={filtersOpen}
        search={pending}
        vendorName={listed.find((e) => e.vendorId === pending.vendor)?.vendorName}
        onChange={update}
        onClose={() => {
          setFiltersOpen(false);
        }}
      />
    </section>
  );
}

const searchDelayMs = 300;

// The URL follows the typed text after a pause; a change from elsewhere, such as Clear, replaces the text.
function SearchBox({ urlQuery, onSearch }: { urlQuery: string; onSearch: (query: string) => void }) {
  const [inputValue, setInputValue] = useState(urlQuery);
  const [lastSentQuery, setLastSentQuery] = useState(urlQuery);
  const [lastUrlQuery, setLastUrlQuery] = useState(urlQuery);
  if (urlQuery !== lastUrlQuery) {
    setLastUrlQuery(urlQuery);
    if (urlQuery !== lastSentQuery) {
      setLastSentQuery(urlQuery);
      setInputValue(urlQuery);
    }
  }
  const sendQuery = (query: string) => {
    setLastSentQuery(query);
    onSearch(query);
  };
  const sendAfterPause = useEffectEvent(sendQuery);
  const query = inputValue.trim();

  useEffect(() => {
    if (query === lastSentQuery) return;
    const timer = setTimeout(() => {
      sendAfterPause(query);
    }, searchDelayMs);
    return () => {
      clearTimeout(timer);
    };
  }, [query, lastSentQuery]);

  return (
    <form
      role="search"
      className="min-w-0 flex-1"
      onSubmit={(event) => {
        event.preventDefault();
        if (query !== lastSentQuery) sendQuery(query);
      }}
    >
      <Input
        type="search"
        aria-label="Search entries"
        placeholder="Search"
        enterKeyHint="search"
        autoComplete="off"
        className="h-11 text-base"
        value={inputValue}
        onChange={(event) => {
          setInputValue(event.target.value);
        }}
      />
    </form>
  );
}

// Only the kinds the filters allow have a total, so a kind with no match still shows as 0.
function summaryKinds(search: EntriesSearch): Kind[] {
  if (search.kind) return [search.kind];
  return search.refunds ? ["expense"] : ["expense", "income"];
}

const kindTotalLabels: Record<Kind, string> = { expense: "Expenses", income: "Income" };

interface SummaryPart {
  text: string;
  rateDate?: string | undefined;
}

// A kind with an amount that has no rate yet keeps its totals as typed.
function summaryParts(summary: EntrySummary, kinds: Kind[], displayCurrency: Currency, currencies: Currency[]) {
  const parts: SummaryPart[] = [{ text: `${String(summary.count)} ${summary.count === 1 ? "entry" : "entries"}` }];
  for (const kind of kinds) {
    const label = kindTotalLabels[kind];
    const converted = summary.displayTotals?.find((t) => t.kind === kind);
    const totals = summary.totals.filter((t) => t.kind === kind);
    if (converted) {
      parts.push({
        text: `${label} ${formatMoney(converted.amount, displayCurrency)}`,
        rateDate: converted.provisional ? converted.rateDate : undefined,
      });
    } else if (totals.length) {
      const amounts = totals.map((t) => formatMoney(t.amount, findCurrency(currencies, t.currency)));
      parts.push({ text: `${label} ${amounts.join(" + ")}` });
    } else {
      parts.push({ text: `${label} ${formatMoney(0, displayCurrency)}` });
    }
  }
  return parts;
}

function SummaryLine({
  filter,
  kinds,
  displayCurrency,
  currencies,
  onClear,
}: {
  filter: EntryFilter;
  kinds: Kind[];
  displayCurrency: Currency;
  currencies: Currency[];
  onClear: () => void;
}) {
  const api = useApi();
  const { data } = useSuspenseQuery(entrySummaryQuery(api, filter));
  return (
    <div className="-mt-1 flex items-center justify-between gap-2 border-b">
      <p role="status" className="text-muted-foreground min-w-0 text-sm tabular-nums">
        {summaryParts(data, kinds, displayCurrency, currencies).map((part, i) => (
          <Fragment key={part.text}>
            {i > 0 && " · "}
            <span className="whitespace-nowrap">
              {part.text}
              {part.rateDate !== undefined && <ProvisionalMarker rateDate={part.rateDate} />}
            </span>
          </Fragment>
        ))}
      </p>
      <Button variant="ghost" className="text-primary h-11 shrink-0 px-2" onClick={onClear}>
        Clear
      </Button>
    </div>
  );
}

function DaySection({
  label,
  entries,
  currencies,
  displayCurrency,
  actions,
}: {
  label: string;
  entries: Entry[];
  currencies: Currency[];
  displayCurrency: string;
  actions: RowActions;
}) {
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <h2 id={id} className="text-muted-foreground pb-1 text-xs font-semibold tracking-wide uppercase">
        {label}
      </h2>
      <ul>
        {entries.map((entry) => (
          <EntryRow
            key={entry.id}
            entry={entry}
            currency={findCurrency(currencies, entry.currency)}
            displayCurrency={findCurrency(currencies, displayCurrency)}
            actions={actions}
          />
        ))}
      </ul>
    </section>
  );
}

const swipeActionsWidth = 160;

// A horizontal touch drag slides the row open over its actions; a vertical one stays a scroll (touch-action: pan-y).
function useSwipe(open: boolean, onOpenChange: (open: boolean) => void) {
  const gesture = useRef<{ x: number; y: number; from: number; swiping: boolean }>(null);
  const swallowClick = useRef(false);
  const [dragged, setDragged] = useState<number>();
  const rest = open ? -swipeActionsWidth : 0;
  const offsetAt = (from: number, dx: number) => Math.min(0, Math.max(-swipeActionsWidth, from + dx));

  return {
    offset: dragged ?? rest,
    dragging: dragged !== undefined,
    handlers: {
      onPointerDown(event: PointerEvent<HTMLElement>) {
        swallowClick.current = false;
        if (event.pointerType === "mouse") return;
        gesture.current = { x: event.clientX, y: event.clientY, from: rest, swiping: false };
      },
      onPointerMove(event: PointerEvent<HTMLElement>) {
        const g = gesture.current;
        if (!g) return;
        const dx = event.clientX - g.x;
        if (!g.swiping) {
          if (Math.abs(dx) < 8) return;
          if (Math.abs(event.clientY - g.y) > Math.abs(dx)) {
            gesture.current = null;
            return;
          }
          g.swiping = true;
          event.currentTarget.setPointerCapture(event.pointerId);
        }
        setDragged(offsetAt(g.from, dx));
      },
      onPointerUp(event: PointerEvent<HTMLElement>) {
        const g = gesture.current;
        gesture.current = null;
        if (!g?.swiping) return;
        swallowClick.current = true;
        setDragged(undefined);
        onOpenChange(offsetAt(g.from, event.clientX - g.x) < -swipeActionsWidth / 2);
      },
      onPointerCancel() {
        gesture.current = null;
        setDragged(undefined);
      },
      // A swipe ends with a click on the link under it, and a tap on an open row only closes it.
      onClickCapture(event: MouseEvent<HTMLElement>) {
        if (!swallowClick.current && !open) return;
        event.preventDefault();
        event.stopPropagation();
        if (!swallowClick.current) onOpenChange(false);
        swallowClick.current = false;
      },
    },
  };
}

function EntryRow({
  entry,
  currency,
  displayCurrency,
  actions,
}: {
  entry: Entry;
  currency: Currency;
  displayCurrency: Currency;
  actions: RowActions;
}) {
  const isRefund = entry.amount < 0;
  const converted = entry.currency === displayCurrency.code ? undefined : entry.converted;
  const title = entry.vendorName ?? entry.categoryName;
  const details = [entry.vendorName ? entry.categoryName : "", entry.note].filter((part) => part !== "").join(" · ");
  const open = actions.openRowId === entry.id;
  const swipe = useSwipe(open, (next) => {
    actions.onSwipe(next ? entry.id : undefined);
  });

  return (
    <li className="relative overflow-hidden border-b">
      <div className="absolute inset-y-0 right-0 flex" inert={!open} aria-hidden={!open}>
        <SwipeAction
          label="Repeat"
          icon={Repeat2}
          className="bg-primary text-primary-foreground"
          onClick={() => {
            actions.onRepeat(entry);
          }}
        />
        <SwipeAction
          label="Delete"
          icon={Trash2}
          className="bg-destructive text-destructive-foreground"
          onClick={() => {
            actions.onDelete(entry);
          }}
        />
      </div>
      <div
        {...swipe.handlers}
        style={{ transform: `translateX(${String(swipe.offset)}px)` }}
        className={cn("bg-background relative flex touch-pan-y items-center", !swipe.dragging && "transition-transform")}
      >
        <Link
          to="/entries/$entryId"
          params={{ entryId: entry.id }}
          draggable={false}
          className="flex min-h-14 min-w-0 flex-1 items-center gap-3 py-2"
        >
          <div className="min-w-0 flex-1">
            <p className="truncate font-medium">{title}</p>
            {(isRefund || details) && (
              <p className="text-muted-foreground truncate text-sm">
                {isRefund && <span className="text-refund font-medium">Refund</span>}
                {isRefund && details && " · "}
                {details}
              </p>
            )}
          </div>
          <span className="flex shrink-0 flex-col items-end tabular-nums">
            <span className={cn("font-semibold", isRefund && "text-refund", entry.kind === "income" && "text-income")}>
              {formatMoney(entry.amount, currency)}
            </span>
            {converted && (
              <span className="text-muted-foreground text-sm">
                {formatMoney(converted.amount, displayCurrency)}
                {converted.provisional && <ProvisionalMarker rateDate={converted.rateDate} />}
              </span>
            )}
          </span>
        </Link>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              className="text-muted-foreground size-11 shrink-0"
              aria-label={`Actions for ${title}`}
            >
              <Ellipsis className="size-5" aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem
              className="min-h-11 text-base"
              onSelect={() => {
                actions.onRepeat(entry);
              }}
            >
              <Repeat2 aria-hidden />
              Repeat
            </DropdownMenuItem>
            <DropdownMenuItem
              variant="destructive"
              className="min-h-11 text-base"
              onSelect={() => {
                actions.onDelete(entry);
              }}
            >
              <Trash2 aria-hidden />
              Delete
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </li>
  );
}

function SwipeAction({
  label,
  icon: Icon,
  className,
  onClick,
}: {
  label: string;
  icon: typeof Trash2;
  className: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn("flex w-20 flex-col items-center justify-center gap-1 text-xs font-medium", className)}
    >
      <Icon className="size-5" aria-hidden />
      {label}
    </button>
  );
}
