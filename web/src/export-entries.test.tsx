import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";

import { fakeEntriesApi, fakeEntry, fakeSessionApi, groceries, server, testEmail, testPassword } from "@/test/api";
import { renderApp } from "@/test/render";

const csv = "kind,entry_date\r\nexpense,2026-03-02\r\n";

let downloads: { name: string; content: string }[];

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-03-02T08:30:00Z") });
  downloads = [];
  const blobs: Blob[] = [];
  // jsdom has neither blob URLs nor downloads.
  URL.createObjectURL = (blob: Blob) => `blob:${String(blobs.push(blob) - 1)}`;
  URL.revokeObjectURL = () => undefined;
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
    const blob = blobs[Number(this.href.replace("blob:", ""))];
    const { download: name } = this;
    void blob?.text().then((content) => downloads.push({ name, content }));
  });
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  Reflect.deleteProperty(navigator, "standalone");
  Reflect.deleteProperty(navigator, "share");
});

function setup(path: string) {
  const session = fakeSessionApi({ loggedIn: true });
  const api = fakeEntriesApi({
    entries: [
      fakeEntry({ entryDate: "2026-03-02", note: "bread" }),
      fakeEntry({ entryDate: "2026-02-20", amount: -100, note: "cracked mug" }),
    ],
    perEUR: { EUR: 1, RSD: 117, USD: 1.25 },
  });
  const exports = { searches: [] as URLSearchParams[], fail: false, held: undefined as Promise<void> | undefined };
  server.use(
    http.get("*/api/entries/export", async ({ request }) => {
      if (!session.loggedIn) return HttpResponse.json({ title: "Unauthorized", status: 401 }, { status: 401 });
      if (exports.fail) return HttpResponse.json({ title: "Service Unavailable", status: 503 }, { status: 503 });
      exports.searches.push(new URL(request.url).searchParams);
      await exports.held;
      return new HttpResponse(csv, {
        headers: {
          "Content-Type": "text/csv",
          "Content-Disposition": 'attachment; filename="spendulum-entries-2026-03-02.csv"',
        },
      });
    }),
  );
  const app = renderApp(path);
  return { app, api, exports, session };
}

async function tapExport() {
  await userEvent.click(await within(await screen.findByRole("main")).findByRole("button", { name: /^Export/ }));
}

async function logInAgain() {
  await userEvent.type(await screen.findByLabelText("Email"), testEmail);
  await userEvent.type(screen.getByLabelText("Password"), testPassword);
  await userEvent.click(screen.getByRole("button", { name: "Log in" }));
}

// What an iPhone adds to a web app opened from the home screen.
function onTheHomeScreen(share: (data: ShareData) => Promise<void>) {
  const shared = vi.fn(share);
  Object.defineProperty(navigator, "standalone", { value: true, configurable: true });
  Object.defineProperty(navigator, "share", { value: shared, configurable: true });
  return shared;
}

describe("exporting entries as CSV", () => {
  it("exports from the entry list with the active search, filters and display currency", async () => {
    localStorage.setItem("spendulum.displayCurrency", "USD");
    const { api, exports } = setup(
      `/entries?q=mug&kind=expense&category=${encodeURIComponent(JSON.stringify([groceries.id]))}&period=last-month&refunds=true`,
    );

    await tapExport();

    await waitFor(() => {
      expect(downloads).toEqual([{ name: "spendulum-entries-2026-03-02.csv", content: csv }]);
    });
    expect(Object.fromEntries(exports.searches[0] ?? [])).toEqual({
      q: "mug",
      kind: "expense",
      categoryId: groceries.id,
      from: "2026-02-01",
      to: "2026-02-28",
      refunds: "true",
      displayCurrency: "USD",
    });
    expect(exports.searches[0]?.toString()).toBe(api.listSearches.at(-1)?.toString());
  });

  it("exports the new search while the list for it is still loading", async () => {
    const { app, api, exports } = setup("/entries");
    await screen.findByText(/bread/);
    const release = api.holdLists();
    await userEvent.type(screen.getByRole("searchbox", { name: "Search entries" }), "mug{Enter}");
    await waitFor(() => {
      expect(app.router.state.location.search).toEqual({ q: "mug" });
    });
    expect(screen.getByText(/bread/)).toBeInTheDocument();

    await tapExport();

    await waitFor(() => {
      expect(exports.searches[0]?.get("q")).toBe("mug");
    });
    release();
  });

  it("exports every entry from More, in the current display currency", async () => {
    localStorage.setItem("spendulum.displayCurrency", "USD");
    const { exports } = setup("/more");

    await tapExport();

    await waitFor(() => {
      expect(downloads).toEqual([{ name: "spendulum-entries-2026-03-02.csv", content: csv }]);
    });
    expect(Object.fromEntries(exports.searches[0] ?? [])).toEqual({ displayCurrency: "USD" });
  });

  it.each(["/entries", "/more"])("says so when the export from %s fails, and exports on another try", async (path) => {
    const { exports } = setup(path);
    exports.fail = true;

    await tapExport();

    expect(await screen.findByText("Could not export. Check your connection and try again.")).toBeInTheDocument();
    expect(downloads).toEqual([]);

    exports.fail = false;
    await tapExport();

    await waitFor(() => {
      expect(downloads).toHaveLength(1);
    });
  });

  it("goes to the login screen when the session has ended", async () => {
    const { session } = setup("/more");
    await screen.findByRole("button", { name: /^Export/ });
    session.loggedIn = false;

    await tapExport();

    expect(await screen.findByRole("button", { name: "Log in" })).toBeInTheDocument();
    expect(downloads).toEqual([]);
  });

  it("stops a running export at the tap on Log out, not only once the server has answered", async () => {
    const { exports } = setup("/more");
    const held = () => {
      let release: () => void = () => undefined;
      const until = new Promise<void>((resolve) => {
        release = resolve;
      });
      return { until, release };
    };
    const [csvAnswer, logoutAnswer] = [held(), held()];
    exports.held = csvAnswer.until;
    server.use(
      http.delete("*/api/session", async () => {
        await logoutAnswer.until;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    await tapExport();
    await waitFor(() => {
      expect(exports.searches).toHaveLength(1);
    });

    await userEvent.click(screen.getByRole("button", { name: "Log out" }));
    csvAnswer.release();

    await waitFor(() => {
      expect(screen.getByRole("button", { name: /^Export/ })).toBeEnabled();
    });
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(downloads).toEqual([]);
    expect(screen.queryByText(/Could not export/)).not.toBeInTheDocument();
    logoutAnswer.release();
    expect(await screen.findByLabelText("Email")).toBeInTheDocument();
  });

  it("stops a running export when the user logs out, so the next user never gets its file", async () => {
    const { app, exports } = setup("/more");
    let release: () => void = () => undefined;
    exports.held = new Promise((resolve) => {
      release = resolve;
    });
    await tapExport();
    await waitFor(() => {
      expect(exports.searches).toHaveLength(1);
    });

    await userEvent.click(screen.getByRole("button", { name: "Log out" }));
    await logInAgain();
    release();
    await app.router.navigate({ to: "/more" });
    await tapExport();

    await waitFor(() => {
      expect(exports.searches).toHaveLength(2);
      expect(downloads).not.toEqual([]);
    });
    expect(downloads).toHaveLength(1);
    expect(screen.queryByText(/Could not export/)).not.toBeInTheDocument();
  });
});

describe("exporting from the web app on iPhone's home screen", () => {
  it("opens the share sheet with the file, because a download there leaves no way back", async () => {
    const share = onTheHomeScreen(() => Promise.resolve());
    setup("/entries");

    await tapExport();

    await waitFor(() => {
      expect(share).toHaveBeenCalledOnce();
    });
    const [file] = share.mock.calls[0]?.[0].files ?? [];
    expect(file?.name).toBe("spendulum-entries-2026-03-02.csv");
    expect(file?.type).toBe("text/csv");
    expect(await file?.text()).toBe(csv);
    expect(downloads).toEqual([]);
  });

  it("offers Save when the export took too long after the tap for the share sheet to open", async () => {
    const share = onTheHomeScreen(() => Promise.resolve());
    share.mockRejectedValueOnce(new DOMException("no user gesture", "NotAllowedError"));
    const { exports } = setup("/entries");
    await tapExport();

    await userEvent.click(await screen.findByRole("button", { name: "Save" }));

    await waitFor(() => {
      expect(share).toHaveBeenCalledTimes(2);
    });
    expect(share.mock.calls[1]).toEqual(share.mock.calls[0]);
    expect(exports.searches).toHaveLength(1);
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
    });
  });

  it("drops a file still waiting for Save when the session ends", async () => {
    onTheHomeScreen(() => Promise.reject(new DOMException("no user gesture", "NotAllowedError")));
    const { app, session } = setup("/entries");
    await tapExport();
    await screen.findByRole("button", { name: "Save" });

    session.loggedIn = false;
    await app.api.GET("/api/entries/export");
    await logInAgain();

    expect(await screen.findByRole("heading", { level: 1, name: "Entries" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
  });

  it("says nothing when the user closes the share sheet", async () => {
    const share = onTheHomeScreen(() => Promise.reject(new DOMException("closed", "AbortError")));
    setup("/entries");

    await tapExport();

    await waitFor(() => {
      expect(share).toHaveBeenCalledOnce();
    });
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "Export" })).toBeEnabled();
    });
    expect(screen.queryByText(/Could not export/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
  });
});
