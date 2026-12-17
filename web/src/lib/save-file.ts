// Answers false when the browser needs another tap before it saves the file.
export async function saveFile(file: File) {
  // On an iPhone's home screen a download leaves a page with no way back: https://bugs.webkit.org/show_bug.cgi?id=290847
  if ("standalone" in navigator && navigator.standalone === true) return shareFile(file);

  const link = document.createElement("a");
  link.href = URL.createObjectURL(file);
  link.download = file.name;
  link.click();
  // Safari reads the file after the click, so releasing it at once would break the download.
  setTimeout(() => {
    URL.revokeObjectURL(link.href);
  }, 60_000);
  return true;
}

async function shareFile(file: File) {
  try {
    await navigator.share({ files: [file] });
  } catch (error) {
    const reason = error instanceof DOMException ? error.name : "";
    // Safari opens the share sheet only shortly after a tap, so a slow export comes too late.
    if (reason === "NotAllowedError") return false;
    // The user closed the share sheet.
    if (reason !== "AbortError") throw error;
  }
  return true;
}
