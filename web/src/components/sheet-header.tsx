import { Button } from "@/components/ui/button";
import { DrawerTitle } from "@/components/ui/drawer";

export function SheetHeader({ title, onClose }: { title: string; onClose: () => void }) {
  return (
    <div className="flex items-center justify-between px-4 pt-2 pb-1">
      <DrawerTitle className="text-base">{title}</DrawerTitle>
      <Button variant="ghost" className="text-primary h-11 px-2" onClick={onClose}>
        Cancel
      </Button>
    </div>
  );
}
