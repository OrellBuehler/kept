import { NAV_COOKIE, type NavGroupKey } from "./nav";

const ONE_YEAR = 60 * 60 * 24 * 365;

export class NavGroups {
  open = $state<NavGroupKey[]>([]);

  constructor(open: NavGroupKey[]) {
    this.open = open;
  }

  set(key: NavGroupKey, open: boolean) {
    const others = this.open.filter((k) => k !== key);
    this.open = open ? [...others, key] : others;
    document.cookie = `${NAV_COOKIE}=${this.open.join(".")}; path=/; max-age=${ONE_YEAR}; samesite=lax`;
  }
}
