import { CancelledError, useMutation, useQueryClient } from "@tanstack/react-query";
import { Download } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import { useApi } from "@/api/context";
import { currenciesQuery, exportQuery, settingsQuery, type EntryFilter } from "@/api/entries";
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
import { displayCurrencyOf } from "@/lib/display-currency";
import { saveFile } from "@/lib/save-file";

function useExport(filter: () => EntryFilter | Promise<EntryFilter>) {
  const api = useApi();
  const queryClient = useQueryClient();
  // Held here, not in a toast, so the file is gone once the user logs out.
  const [unsaved, setUnsaved] = useState<File>();
  const { mutate, isPending } = useMutation({
    mutationFn: async (ready: File | undefined) => {
      const file = ready ?? (await queryClient.query(exportQuery(api, await filter())));
      setUnsaved((await saveFile(file)) ? undefined : file);
    },
    onError: (error) => {
      if (!(error instanceof CancelledError)) toast.error("Could not export. Check your connection and try again.");
    },
  });
  return {
    isPending,
    start: () => {
      mutate(undefined);
    },
    savePrompt: unsaved && (
      <AlertDialog
        open
        onOpenChange={() => {
          setUnsaved(undefined);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>The export is ready</AlertDialogTitle>
            <AlertDialogDescription>{unsaved.name}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel className="h-11">Cancel</AlertDialogCancel>
            <Button
              className="h-11"
              disabled={isPending}
              onClick={() => {
                mutate(unsaved);
              }}
            >
              Save
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    ),
  };
}

export function ExportButton({ filter }: { filter: EntryFilter }) {
  const { start, isPending, savePrompt } = useExport(() => filter);
  return (
    <>
      <Button variant="ghost" size="icon" className="size-11" aria-label="Export" disabled={isPending} onClick={start}>
        <Download className="size-5" aria-hidden />
      </Button>
      {savePrompt}
    </>
  );
}

export function ExportAllRow() {
  const api = useApi();
  const queryClient = useQueryClient();
  const { start, isPending, savePrompt } = useExport(async () => {
    const [settings, currencies] = await Promise.all([
      queryClient.query(settingsQuery(api)),
      queryClient.query(currenciesQuery(api)),
    ]);
    return { displayCurrency: displayCurrencyOf(settings.primaryCurrency, currencies) };
  });
  return (
    <>
      <button
        type="button"
        className="flex h-12 w-full items-center gap-3 border-b font-medium disabled:opacity-50"
        disabled={isPending}
        onClick={start}
      >
        <Download className="text-muted-foreground size-5" aria-hidden />
        Export
        <span className="text-muted-foreground ml-auto text-sm font-normal">All entries as CSV</span>
      </button>
      {savePrompt}
    </>
  );
}
