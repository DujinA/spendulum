import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { fakeEntriesApi, fakeSessionApi, fakeVendor, fakeVendorsApi, type FakeVendorsOptions } from "@/test/api";
import { renderApp } from "@/test/render";

const maxi = fakeVendor({ name: "Maxi", useCount: 12 });
const maxy = fakeVendor({ name: "Maxy", useCount: 3 });
const kafeterija = fakeVendor({ name: "Kafeterija", useCount: 4 });
const mesara = fakeVendor({ name: "Mesara" });
const knjizara = fakeVendor({ name: "Stara Knjižara", archived: true, useCount: 2 });

async function openVendors(options: FakeVendorsOptions = {}) {
  fakeSessionApi({ loggedIn: true });
  fakeEntriesApi();
  const fake = fakeVendorsApi({ vendors: [maxi, maxy, kafeterija, mesara, knjizara], ...options });
  const { router } = renderApp("/more/vendors");
  await screen.findByRole("heading", { level: 1, name: "Vendors" });
  await settled();
  return { fake, router };
}

// Waits until the lists show the server's answer for the typed name.
async function settled() {
  await waitFor(() => {
    expect(screen.getByRole("region", { name: "Results" })).toHaveAttribute("aria-busy", "false");
  });
}

function rows(name: string) {
  const list = screen.queryByRole("list", { name });
  if (!list) return [];
  return within(list)
    .getAllByRole("button")
    .map((b) => b.textContent);
}

async function openVendor(name: string) {
  await userEvent.click(screen.getByRole("button", { name }));
  return screen.findByRole("dialog", { name: "Edit vendor" });
}

async function closed(element: HTMLElement) {
  await waitFor(() => {
    expect(element).not.toBeInTheDocument();
  });
}

async function rename(sheet: HTMLElement, name: string) {
  const field = within(sheet).getByLabelText("Name");
  await userEvent.clear(field);
  await userEvent.type(field, name);
  await userEvent.click(within(sheet).getByRole("button", { name: "Save" }));
}

async function search(name: string) {
  const box = screen.getByRole("searchbox", { name: "Search vendors" });
  await userEvent.clear(box);
  if (name) await userEvent.type(box, name);
  await settled();
}

describe("More → Vendors", () => {
  it("is reached from More", async () => {
    fakeSessionApi({ loggedIn: true });
    fakeEntriesApi();
    fakeVendorsApi({ vendors: [maxi] });
    const { router } = renderApp("/more");

    await userEvent.click(await screen.findByRole("link", { name: "Vendors" }));

    expect(await screen.findByRole("heading", { level: 1, name: "Vendors" })).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/more/vendors");
  });

  it("lists the vendors with their use counts, most used first, and the archived ones in their own group", async () => {
    await openVendors();

    expect(screen.getByRole("searchbox", { name: "Search vendors" })).toBeInTheDocument();
    expect(rows("Vendors")).toEqual(["Maxi12 entries", "Kafeterija4 entries", "Maxy3 entries", "Mesara0 entries"]);
    expect(screen.getByRole("heading", { level: 2, name: "Archived" })).toBeInTheDocument();
    expect(rows("Archived vendors")).toEqual(["Stara Knjižara2 entries"]);
  });

  it("finds vendors by a typed name, archived ones too, and keeps the name in the URL", async () => {
    const { router } = await openVendors();

    await search("knjiz");
    expect(rows("Vendors")).toEqual([]);
    expect(rows("Archived vendors")).toEqual(["Stara Knjižara2 entries"]);

    await search("MAX");
    expect(rows("Vendors")).toEqual(["Maxi12 entries", "Maxy3 entries"]);
    expect(screen.queryByRole("list", { name: "Archived vendors" })).not.toBeInTheDocument();
    await waitFor(() => {
      expect(router.state.location.search).toEqual({ q: "MAX" });
    });

    await search("zzz");
    expect(screen.getByText("No vendor matches “zzz”.")).toBeInTheDocument();
  });

  it("opens with the name in the URL already searched", async () => {
    fakeSessionApi({ loggedIn: true });
    fakeEntriesApi();
    fakeVendorsApi({ vendors: [maxi, maxy, kafeterija] });
    renderApp("/more/vendors?q=kafe");

    expect(await screen.findByRole("searchbox", { name: "Search vendors" })).toHaveValue("kafe");
    await waitFor(() => {
      expect(rows("Vendors")).toEqual(["Kafeterija4 entries"]);
    });
  });

  it("renames a vendor in its sheet, and the list shows the new name", async () => {
    const { fake } = await openVendors();

    const sheet = await openVendor("Maxi");
    expect(within(sheet).getByText("12 entries")).toBeInTheDocument();
    await rename(sheet, " Maxi Market ");
    await closed(sheet);

    expect(fake.changes).toEqual([{ id: maxi.id, body: { name: "Maxi Market" } }]);
    await waitFor(() => {
      expect(rows("Vendors")[0]).toBe("Maxi Market12 entries");
    });
  });

  it("keeps Save disabled until the name has text, and shows the server's reason for refusing a name", async () => {
    await openVendors();

    const sheet = await openVendor("Maxi");
    const field = within(sheet).getByLabelText("Name");
    await userEvent.clear(field);
    expect(within(sheet).getByRole("button", { name: "Save" })).toBeDisabled();

    await rename(sheet, "!?");
    expect(await within(sheet).findByRole("alert")).toHaveTextContent("A name needs at least one letter or digit.");
  });

  it("offers to merge into the vendor whose name a rename takes, behind a dialog that counts the entries that will move", async () => {
    const { fake } = await openVendors();

    const sheet = await openVendor("Maxy");
    await rename(sheet, "MAXI ");

    const alert = await within(sheet).findByRole("alert");
    expect(alert).toHaveTextContent("A vendor named “Maxi” already exists.");
    await userEvent.click(within(alert).getByRole("button", { name: "Merge into Maxi" }));

    const dialog = await screen.findByRole("alertdialog", { name: "Merge “Maxy” into “Maxi”?" });
    expect(dialog).toHaveTextContent("3 entries will move to “Maxi”, and “Maxy” will be deleted. This cannot be undone.");
    expect(fake.merges).toEqual([]);
  });

  it("drops the offer to merge once the refused name is edited", async () => {
    await openVendors();

    const sheet = await openVendor("Maxy");
    await rename(sheet, "Maxi");
    await within(sheet).findByRole("button", { name: "Merge into Maxi" });
    await userEvent.type(within(sheet).getByRole("textbox", { name: "Name" }), "mum");

    expect(within(sheet).queryByRole("alert")).not.toBeInTheDocument();
    expect(within(sheet).queryByRole("button", { name: "Merge into Maxi" })).not.toBeInTheDocument();
  });

  it("merges only once the dialog is confirmed, and offers no Undo", async () => {
    const { fake } = await openVendors();

    const sheet = await openVendor("Maxy");
    await rename(sheet, "Maxi");
    await userEvent.click(await within(sheet).findByRole("button", { name: "Merge into Maxi" }));
    let dialog = await screen.findByRole("alertdialog", { name: "Merge “Maxy” into “Maxi”?" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await closed(dialog);
    expect(fake.merges).toEqual([]);

    await userEvent.click(within(sheet).getByRole("button", { name: "Merge into Maxi" }));
    dialog = await screen.findByRole("alertdialog", { name: "Merge “Maxy” into “Maxi”?" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Merge" }));
    await closed(sheet);

    expect(fake.merges).toEqual([{ id: maxy.id, body: { survivorId: maxi.id } }]);
    await waitFor(() => {
      expect(rows("Vendors")).toEqual(["Maxi15 entries", "Kafeterija4 entries", "Mesara0 entries"]);
    });
    expect(screen.queryByRole("button", { name: "Undo" })).not.toBeInTheDocument();
  });

  it("merges into a vendor picked by searching in the sheet, an archived one only by its exact name, never the vendor itself", async () => {
    const { fake } = await openVendors();

    const sheet = await openVendor("Maxy");
    await userEvent.click(within(sheet).getByRole("button", { name: "Merge" }));
    const picker = await screen.findByRole("dialog", { name: "Merge “Maxy” into…" });
    const listed = () => {
      const list = within(picker).queryByRole("list", { name: "Vendors" });
      return list ? within(list).getAllByRole("button").map((b) => b.getAttribute("aria-label")) : [];
    };
    const pickable = async (name: string) => {
      const box = within(picker).getByRole("searchbox", { name: "Search vendors" });
      await userEvent.clear(box);
      await userEvent.type(box, name);
      await waitFor(() => {
        expect(within(picker).getByRole("region", { name: "Results" })).toHaveAttribute("aria-busy", "false");
      });
      return listed();
    };
    await waitFor(() => {
      expect(listed()).toEqual(["Maxi", "Kafeterija", "Mesara"]);
    });
    expect(await pickable("max")).toEqual(["Maxi"]);
    expect(await pickable("knj")).toEqual([]);
    expect(await pickable("stara knjizara")).toEqual(["Stara Knjižara"]);
    expect(within(picker).getByRole("button", { name: "Stara Knjižara" })).toHaveAccessibleDescription("Archived · 2 entries");

    await userEvent.click(within(picker).getByRole("button", { name: "Stara Knjižara" }));
    const dialog = await screen.findByRole("alertdialog", { name: "Merge “Maxy” into “Stara Knjižara”?" });
    expect(dialog).toHaveTextContent("3 entries will move to “Stara Knjižara”");
    await userEvent.click(within(dialog).getByRole("button", { name: "Merge" }));
    await closed(picker);

    expect(fake.merges).toEqual([{ id: maxy.id, body: { survivorId: knjizara.id } }]);
  });

  it("archives a vendor: it moves to Archived and leaves the keypad's Vendor sheet, where its exact name still finds it", async () => {
    const { fake } = await openVendors();

    const sheet = await openVendor("Kafeterija");
    await userEvent.click(within(sheet).getByRole("button", { name: "Archive" }));
    await closed(sheet);

    expect(fake.changes).toEqual([{ id: kafeterija.id, body: { archived: true } }]);
    await waitFor(() => {
      expect(rows("Archived vendors")).toEqual(["Kafeterija4 entries", "Stara Knjižara2 entries"]);
    });

    await userEvent.click(within(screen.getByRole("navigation", { name: "Tabs" })).getByRole("link", { name: "Add entry" }));
    await userEvent.click(await screen.findByRole("button", { name: /^Vendor/ }));
    const vendorSheet = await screen.findByRole("dialog", { name: "Vendor" });
    const results = within(vendorSheet).getByRole("region", { name: "Results" });
    await waitFor(() => {
      expect(results).toHaveAttribute("aria-busy", "false");
    });
    expect(within(vendorSheet).getByRole("list", { name: "Vendors" })).not.toHaveTextContent("Kafeterija");

    await userEvent.type(within(vendorSheet).getByRole("searchbox", { name: "Search" }), "kafeterija");
    expect(await within(vendorSheet).findByRole("button", { name: "Kafeterija" })).toHaveAccessibleDescription(
      "Archived · 4×",
    );
  });

  it("unarchives an archived vendor", async () => {
    const { fake } = await openVendors();

    const sheet = await openVendor("Stara Knjižara");
    expect(within(sheet).getByText("2 entries, archived")).toBeInTheDocument();
    await userEvent.click(within(sheet).getByRole("button", { name: "Unarchive" }));
    await closed(sheet);

    expect(fake.changes).toEqual([{ id: knjizara.id, body: { archived: false } }]);
    await waitFor(() => {
      expect(rows("Vendors")).toContain("Stara Knjižara2 entries");
    });
    expect(screen.queryByRole("list", { name: "Archived vendors" })).not.toBeInTheDocument();
  });

  it("deletes a vendor that has no entries", async () => {
    const { fake } = await openVendors();

    const sheet = await openVendor("Mesara");
    await userEvent.click(within(sheet).getByRole("button", { name: "Delete" }));
    await closed(sheet);

    expect(fake.deletes).toEqual([mesara.id]);
    await waitFor(() => {
      expect(rows("Vendors")).toEqual(["Maxi12 entries", "Kafeterija4 entries", "Maxy3 entries"]);
    });
  });

  it("refuses to delete a vendor with entries, deleted ones included, and offers Archive or Merge instead", async () => {
    const { fake } = await openVendors({ vendors: [maxi, maxy, kafeterija, { ...mesara, entryCount: 2 }, knjizara] });

    let sheet = await openVendor("Mesara");
    await userEvent.click(within(sheet).getByRole("button", { name: "Delete" }));
    let alert = await within(sheet).findByRole("alert");
    expect(alert).toHaveTextContent(
      "This vendor still has entries, deleted ones included, so it cannot be deleted. Archive it or merge it into another vendor instead.",
    );
    await userEvent.click(within(alert).getByRole("button", { name: "Archive" }));
    await closed(sheet);
    expect(fake.changes).toEqual([{ id: mesara.id, body: { archived: true } }]);

    sheet = await openVendor("Maxy");
    await userEvent.click(within(sheet).getByRole("button", { name: "Delete" }));
    alert = await within(sheet).findByRole("alert");
    await userEvent.click(within(alert).getByRole("button", { name: "Merge" }));
    expect(await screen.findByRole("dialog", { name: "Merge “Maxy” into…" })).toBeInTheDocument();
    expect(fake.deletes).toEqual([mesara.id, maxy.id]);
  });

  it("counts deleted entries among those a merge will move, though the list does not", async () => {
    const { fake } = await openVendors({ vendors: [maxi, maxy, kafeterija, { ...mesara, entryCount: 2 }, knjizara] });
    expect(rows("Vendors")).toContain("Mesara0 entries");

    const sheet = await openVendor("Mesara");
    await userEvent.click(within(sheet).getByRole("button", { name: "Merge" }));
    const picker = await screen.findByRole("dialog", { name: "Merge “Mesara” into…" });
    await userEvent.click(await within(picker).findByRole("button", { name: "Maxi" }));

    const dialog = await screen.findByRole("alertdialog", { name: "Merge “Mesara” into “Maxi”?" });
    expect(dialog).toHaveTextContent("2 entries will move to “Maxi”, and “Mesara” will be deleted.");
    await userEvent.click(within(dialog).getByRole("button", { name: "Merge" }));
    await closed(picker);
    expect(fake.merges).toEqual([{ id: mesara.id, body: { survivorId: maxi.id } }]);
  });
});
