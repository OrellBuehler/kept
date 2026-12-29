import { expect, it } from "vitest";
import { clientName } from "./user-agent";

it.each([
  [
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:145.0) Gecko/20100101 Firefox/145.0",
    "Firefox on macOS",
  ],
  [
    "Mozilla/5.0 (iPhone; CPU iPhone OS 18_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Mobile/15E148 Safari/604.1",
    "Safari on iPhone",
  ],
  [
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36 Edg/142.0.0.0",
    "Edge on Windows",
  ],
  [
    "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Mobile Safari/537.36",
    "Chrome on Android",
  ],
  ["Kept-iOS/0.10.0", "Kept for iPhone 0.10.0"],
  ["Kept-Android/0.10.0", "Kept for Android 0.10.0"],
  ["python-requests/2.32", "python-requests/2.32"],
  ["x".repeat(80), `${"x".repeat(59)}…`],
])("names %s", (userAgent, name) => {
  expect(clientName(userAgent)).toBe(name);
});
