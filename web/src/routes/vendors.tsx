import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import { useId, useState, type SubmitEvent } from "react";

import { ApiError, saveError } from "@/api/client";
import { useApi } from "@/api/context";
import { invalidateEntries } from "@/api/entries";
import {
  allVendorsQuery,
  deleteVendor,
  mergeVendor,
  pickableVendorsQuery,
  updateVendor,
  VendorNameTakenError,
  type Vendor,
  type VendorChange,
} from "@/api/vendors";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerContent, DrawerTitle } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { cn } from "@/lib/utils";

// The server answers 409 and 422 with a detail written for the user.
function errorMessage(error: Error) {
  if (error instanceof ApiError && error.status === 409) return error.message;
  return saveError(error);
}

function entriesLabel(count: number) {
  return `${String(count)} ${count === 1 ? "entry" : "entries"}`;
}

export function VendorsScreen({ initialName }: { initialName: string }) {
  const api = useApi();
  const navigate = useNavigate();
  const [typed, setTyped] = useState(initialName);
  const name = typed.trim();
  const { data, isFetching, isPlaceholderData } = useQuery({
    ...allVendorsQuery(api, name),
    placeholderData: keepPreviousData,
  });
  const archivedHeadingId = useId();
  const active = data?.filter((v) => !v.archived) ?? [];
  const archived = data?.filter((v) => v.archived) ?? [];
  const [editing, setEditing] = useState<Vendor>();
  const [sheetOpen, setSheetOpen] = useState(false);
  // A new key per opening resets the sheet.
  const [openings, setOpenings] = useState(0);

  function edit(vendor: Vendor) {
    setEditing(vendor);
    setSheetOpen(true);
    setOpenings((n) => n + 1);
  }

  function close() {
    setSheetOpen(false);
  }

  function onType(value: string) {
    setTyped(value);
    void navigate({ to: "/more/vendors", search: value.trim() ? { q: value } : {}, replace: true });
  }

  return (
    <section className="flex flex-col gap-6 md:max-w-2xl">
      <header className="flex flex-col items-start gap-1">
        <Link to="/more" className="text-primary -ml-1 flex h-11 items-center gap-0.5 text-sm font-medium">
          <ChevronLeft className="size-5" aria-hidden />
          More
        </Link>
        <h1 className="text-2xl font-semibold tracking-tight">Vendors</h1>
      </header>

      <form
        role="search"
        onSubmit={(event) => {
          event.preventDefault();
        }}
      >
        <Input
          type="search"
          aria-label="Search vendors"
          autoComplete="off"
          enterKeyHint="search"
          placeholder="Search"
          className="h-11"
          value={typed}
          onChange={(event) => {
            onType(event.target.value);
          }}
        />
      </form>

      <section aria-label="Results" aria-busy={isFetching || isPlaceholderData} className="flex flex-col gap-6">
        {active.length > 0 && <VendorList label="Vendors" vendors={active} onEdit={edit} />}

        {archived.length > 0 && (
          <section aria-labelledby={archivedHeadingId} className="flex flex-col gap-1">
            <h2 id={archivedHeadingId} className="text-muted-foreground text-xs font-semibold tracking-wide uppercase">
              Archived
            </h2>
            <VendorList label="Archived vendors" vendors={archived} className="text-muted-foreground" onEdit={edit} />
          </section>
        )}

        {data?.length === 0 && (
          <p className="text-muted-foreground text-sm">
            {name ? `No vendor matches “${name}”.` : "No vendors yet. Recording an entry with a vendor adds it."}
          </p>
        )}
      </section>

      <Drawer
        open={sheetOpen}
        onOpenChange={(open) => {
          if (!open) close();
        }}
      >
        <DrawerContent aria-describedby={undefined} className="pb-[env(safe-area-inset-bottom)] md:mx-auto md:max-w-md">
          {editing && <EditVendor key={openings} vendor={editing} onDone={close} />}
        </DrawerContent>
      </Drawer>
    </section>
  );
}

function VendorList({
  label,
  vendors,
  className,
  marksArchived = false,
  onEdit,
}: {
  label: string;
  vendors: Vendor[];
  className?: string;
  marksArchived?: boolean;
  onEdit: (vendor: Vendor) => void;
}) {
  return (
    <ul aria-label={label} className="border-t">
      {vendors.map((vendor) => (
        <VendorRow
          key={vendor.id}
          vendor={vendor}
          className={className}
          marksArchived={marksArchived}
          onClick={() => {
            onEdit(vendor);
          }}
        />
      ))}
    </ul>
  );
}

function VendorRow({
  vendor,
  className,
  marksArchived,
  onClick,
}: {
  vendor: Vendor;
  className?: string | undefined;
  marksArchived: boolean;
  onClick: () => void;
}) {
  const countId = useId();
  const count = entriesLabel(vendor.useCount);
  return (
    <li className="border-b">
      <button
        type="button"
        aria-label={vendor.name}
        aria-describedby={countId}
        onClick={onClick}
        className={cn("flex min-h-12 w-full items-center justify-between gap-3 py-2 text-left", className)}
      >
        <span className="min-w-0 truncate font-medium">{vendor.name}</span>
        <span id={countId} className="text-muted-foreground shrink-0 text-sm tabular-nums">
          {marksArchived && vendor.archived ? `Archived · ${count}` : count}
        </span>
      </button>
    </li>
  );
}

function SheetHeader({ title, onClose }: { title: string; onClose: () => void }) {
  return (
    <div className="flex items-center justify-between gap-2 px-4 pt-2 pb-1">
      <DrawerTitle className="min-w-0 truncate text-base">{title}</DrawerTitle>
      <Button variant="ghost" className="text-primary h-11 px-2" onClick={onClose}>
        Cancel
      </Button>
    </div>
  );
}

function EditVendor({ vendor, onDone }: { vendor: Vendor; onDone: () => void }) {
  const api = useApi();
  const queryClient = useQueryClient();
  const nameId = useId();
  const [name, setName] = useState(vendor.name);
  const [picking, setPicking] = useState(false);
  const [survivor, setSurvivor] = useState<Vendor>();

  // Entries show their vendor's name, and the Vendor sheet ranks vendors, so both reload.
  async function done() {
    await invalidateEntries(queryClient);
    onDone();
  }

  const change = useMutation({
    mutationFn: (body: VendorChange) => updateVendor(api, vendor.id, body),
    onSuccess: done,
  });
  const merge = useMutation({
    mutationFn: (into: Vendor) => mergeVendor(api, vendor.id, into.id),
    onSuccess: done,
  });
  const remove = useMutation({
    mutationFn: () => deleteVendor(api, vendor.id),
    onSuccess: done,
  });
  const pending = change.isPending || merge.isPending || remove.isPending;
  const taken = change.error instanceof VendorNameTakenError ? change.error.vendor : undefined;
  const inUse = remove.error instanceof ApiError && remove.error.status === 409;

  function run(action: () => void) {
    change.reset();
    remove.reset();
    action();
  }

  function archive(archived: boolean) {
    run(() => {
      change.mutate({ archived });
    });
  }

  function pickSurvivor() {
    run(() => {
      setPicking(true);
    });
  }

  function save(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault();
    if (name.trim() && !pending) {
      run(() => {
        change.mutate({ name: name.trim() });
      });
    }
  }

  const confirm = survivor && (
    <ConfirmMerge
      vendor={vendor}
      survivor={survivor}
      pending={merge.isPending}
      error={merge.error}
      onConfirm={() => {
        merge.mutate(survivor);
      }}
      onCancel={() => {
        merge.reset();
        setSurvivor(undefined);
      }}
    />
  );

  if (picking) {
    return (
      <>
        <MergePicker
          vendor={vendor}
          onPick={setSurvivor}
          onBack={() => {
            setPicking(false);
          }}
        />
        {confirm}
      </>
    );
  }

  return (
    <>
      <SheetHeader title="Edit vendor" onClose={onDone} />
      <form className="flex flex-col gap-4 px-4 pt-2 pb-4" onSubmit={save}>
        <p className="text-muted-foreground text-sm">
          {entriesLabel(vendor.useCount)}
          {vendor.archived && ", archived"}
        </p>
        <div className="flex flex-col gap-2">
          <Label htmlFor={nameId}>Name</Label>
          <Input
            id={nameId}
            autoComplete="off"
            className="h-11"
            value={name}
            disabled={pending}
            onChange={(event) => {
              setName(event.target.value);
              change.reset();
            }}
          />
        </div>
        {change.error && (
          <div role="alert" className="text-destructive flex flex-col items-start gap-2 text-sm">
            {errorMessage(change.error)}
            {taken && (
              <Button
                type="button"
                variant="outline"
                className="text-foreground h-11 max-w-full"
                disabled={pending}
                onClick={() => {
                  setSurvivor(taken);
                }}
              >
                <span className="truncate">Merge into {taken.name}</span>
              </Button>
            )}
          </div>
        )}
        {remove.error && (
          <div role="alert" className="text-destructive flex flex-col items-start gap-2 text-sm">
            {errorMessage(remove.error)}
            {inUse && (
              <div className="flex gap-2">
                {!vendor.archived && (
                  <Button
                    type="button"
                    variant="outline"
                    className="text-foreground h-11"
                    disabled={pending}
                    onClick={() => {
                      archive(true);
                    }}
                  >
                    Archive
                  </Button>
                )}
                <Button type="button" variant="outline" className="text-foreground h-11" disabled={pending} onClick={pickSurvivor}>
                  Merge
                </Button>
              </div>
            )}
          </div>
        )}
        <Button type="submit" className="h-11" disabled={!name.trim() || pending}>
          Save
        </Button>
        <div className="grid grid-cols-3 gap-2">
          <Button
            type="button"
            variant="outline"
            className="h-11"
            disabled={pending}
            onClick={() => {
              archive(!vendor.archived);
            }}
          >
            {vendor.archived ? "Unarchive" : "Archive"}
          </Button>
          <Button type="button" variant="outline" className="h-11" disabled={pending} onClick={pickSurvivor}>
            Merge
          </Button>
          <Button
            type="button"
            variant="outline"
            className="text-destructive h-11"
            disabled={pending}
            onClick={() => {
              run(() => {
                remove.mutate();
              });
            }}
          >
            Delete
          </Button>
        </div>
      </form>
      {confirm}
    </>
  );
}

function MergePicker({ vendor, onPick, onBack }: { vendor: Vendor; onPick: (survivor: Vendor) => void; onBack: () => void }) {
  const api = useApi();
  const [typed, setTyped] = useState("");
  const { data, isFetching, isPlaceholderData } = useQuery({
    ...pickableVendorsQuery(api, typed.trim()),
    placeholderData: keepPreviousData,
  });
  const others = data?.filter((v) => v.id !== vendor.id) ?? [];

  return (
    <>
      <div className="flex items-center justify-between gap-2 px-4 pt-2 pb-1">
        <DrawerTitle className="min-w-0 truncate text-base">Merge “{vendor.name}” into…</DrawerTitle>
        <Button variant="ghost" className="text-primary h-11 px-2" onClick={onBack}>
          Back
        </Button>
      </div>
      <div className="flex flex-col gap-2 px-4 pt-2 pb-4">
        <Input
          type="search"
          aria-label="Search vendors"
          autoComplete="off"
          enterKeyHint="search"
          placeholder="Search"
          className="h-11"
          value={typed}
          onChange={(event) => {
            setTyped(event.target.value);
          }}
        />
        <section aria-label="Results" aria-busy={isFetching || isPlaceholderData} className="max-h-[50vh] overflow-y-auto">
          {others.length > 0 && <VendorList label="Vendors" vendors={others} marksArchived onEdit={onPick} />}
        </section>
      </div>
    </>
  );
}

function ConfirmMerge({
  vendor,
  survivor,
  pending,
  error,
  onConfirm,
  onCancel,
}: {
  vendor: Vendor;
  survivor: Vendor;
  pending: boolean;
  error: Error | null;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <AlertDialog
      open
      onOpenChange={(open) => {
        if (!open) onCancel();
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            Merge “{vendor.name}” into “{survivor.name}”?
          </AlertDialogTitle>
          <AlertDialogDescription>
            {entriesLabel(vendor.entryCount)} will move to “{survivor.name}”, and “{vendor.name}” will be deleted. This
            cannot be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        {error && (
          <p role="alert" className="text-destructive text-sm">
            {saveError(error)}
          </p>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel className="h-11" disabled={pending}>
            Cancel
          </AlertDialogCancel>
          <Button
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90 h-11"
            disabled={pending}
            onClick={onConfirm}
          >
            Merge
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
