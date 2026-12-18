// Chinese translations keyed by the English source string. Missing entries
// fall back to English, so the UI never shows a raw key.
//
// Keep machine identifiers, protocol names, API values and log/evidence text
// untranslated. Only user-facing labels, descriptions and help copy belong
// here.

import { zhCore } from "./zh/core"
import { zhDetection } from "./zh/detection"
import { zhInspection } from "./zh/inspection"
import { zhNodes } from "./zh/nodes"
import { zhRouting } from "./zh/routing"
import { zhWorkspace } from "./zh/workspace"

export const zh: Record<string, string> = {
  ...zhCore,
  ...zhInspection,
  ...zhNodes,
  ...zhDetection,
  ...zhWorkspace,
  ...zhRouting,
}
