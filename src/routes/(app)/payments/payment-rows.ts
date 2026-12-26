import type { Component } from "svelte";
import ArrowLeftRightIcon from "@lucide/svelte/icons/arrow-left-right";
import CircleDashedIcon from "@lucide/svelte/icons/circle-dashed";
import { categoryIcon } from "$lib/components/category-icons";
import type { CategoryOption } from "$lib/category-types";
import type { Minor } from "$lib/money";
import type { TransactionView } from "$lib/server/ledger/transactions";

export interface PaymentRow {
  id: string;
  date: string;
  title: string;
  /** An extra line, e.g. the text a search matched. */
  extra?: string | null;
  meta: string[];
  /** Further categories of a split payment, shown after `meta[at]`. */
  more?: { at: number; count: number };
  amount: Minor;
  currency: string;
  icon?: Component;
  color?: string | null;
  note?: boolean;
  receipt?: boolean;
  warning?: string | null;
  muted?: boolean;
  href?: string;
}

export function paymentTitle(tx: {
  counterpartyName?: string | null;
  description?: string | null;
}) {
  return tx.counterpartyName ?? tx.description ?? "No description";
}

function matched(
  tx: TransactionView,
  search: string,
  displayIban: (iban: string) => string | null,
) {
  const needle = search.trim().toLowerCase();
  if (needle === "" || paymentTitle(tx).toLowerCase().includes(needle)) {
    return null;
  }
  const text = [
    tx.description,
    tx.note,
    tx.reference,
    tx.counterpartyName,
  ].find((t) => t?.toLowerCase().includes(needle));
  if (text) return text;
  const compact = needle.replace(/\s+/g, "");
  if (compact === "") return null;
  if (tx.reference?.toLowerCase().includes(compact)) return tx.reference;
  return tx.counterpartyIban?.toLowerCase().includes(compact)
    ? displayIban(tx.counterpartyIban)
    : null;
}

export function toPaymentRow(
  tx: TransactionView,
  opts: {
    categories: CategoryOption[];
    currency: string;
    accountName?: string | null;
    search?: string;
    /** How many files are attached. */
    receipts?: number;
    displayIban: (iban: string) => string | null;
    href?: string;
  },
): PaymentRow {
  const category = opts.categories.find((c) => c.id === tx.categoryId);
  const parent = category?.parentId
    ? opts.categories.find((c) => c.id === category.parentId)
    : undefined;

  const meta: string[] = [];
  let categoryAt: number | undefined;
  if (tx.transfer) {
    const peer = tx.transfer.peerAccountName;
    meta.push(
      paymentTitle(tx) === peer
        ? "Transfer"
        : `${tx.transfer.direction === "out" ? "To" : "From"} ${peer}`,
    );
    if (category) categoryAt = meta.push(category.name) - 1;
  } else {
    categoryAt = meta.push(category?.name ?? "Uncategorized") - 1;
  }
  if (opts.accountName) meta.push(opts.accountName);

  return {
    id: tx.id,
    date: tx.bookingDate,
    title: paymentTitle(tx),
    extra: matched(tx, opts.search ?? "", opts.displayIban),
    meta,
    more:
      categoryAt !== undefined && tx.splits?.length
        ? { at: categoryAt, count: tx.splits.length }
        : undefined,
    amount: tx.amount,
    currency: opts.currency,
    icon: tx.transfer
      ? ArrowLeftRightIcon
      : category
        ? categoryIcon(category.icon ?? parent?.icon ?? null)
        : CircleDashedIcon,
    color: tx.transfer ? null : (category?.color ?? parent?.color ?? null),
    note: !!tx.note,
    receipt: !!opts.receipts,
    warning:
      tx.transfer?.status === "needs_amount"
        ? "Needs amount"
        : tx.mirrorOf?.noBankCounterpart
          ? "Not in your bank statement"
          : null,
    href: opts.href,
  };
}
