package ch.orellbuehler.kept

import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpStatusCode
import io.ktor.http.headersOf
import kotlinx.coroutines.test.runTest
import kotlinx.datetime.LocalDate
import kotlinx.datetime.TimeZone
import kotlinx.datetime.atTime
import kotlinx.datetime.toInstant
import kotlinx.serialization.encodeToString
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Instant

class RemindersTest {
    private fun bill(
        id: String,
        due: String,
    ) = ReminderBill(id = id, creditorName = "Example Supplier", remaining = 1000, currency = "CHF", dueDate = due)

    // 2026-03-10T12:00:00Z
    private val now = 1773144000L

    private fun at(
        date: String,
        hour: Int,
    ) = LocalDate
        .parse(date)
        .atTime(hour, 0)
        .toInstant(TimeZone.UTC)
        .epochSeconds

    private fun dueEvent(
        id: String,
        due: String,
    ) = ReminderEvent("bill-due:$id:$due", "bill-due", "Bill due soon", "…")

    /** A signed-in device that syncs against a server answering [snapshot]. */
    private class Device {
        var snapshot = ReminderSnapshot()
        var blurAmounts = false
        var ibanDisplay = "full"
        var overdueBills = 0
        val prefs = MemoryStore().apply { set("server.url", "https://kept.example.org") }
        val sdk =
            KeptSdk(
                MemoryStore().apply { set("session.token", "tok") },
                prefs,
                engine =
                    MockEngine { request ->
                        respond(
                            if (request.url.encodedPath.endsWith("/session")) {
                                """{"user":{"id":"u1","username":"alice"},"overdueBills":$overdueBills,""" +
                                    """"preferences":{"blurAmounts":$blurAmounts,"ibanDisplay":"$ibanDisplay"}}"""
                            } else {
                                KeptJson.encodeToString(snapshot)
                            },
                            HttpStatusCode.OK,
                            headersOf(HttpHeaders.ContentType, "application/json"),
                        )
                    },
            )
        val reminders = sdk.reminders

        /** What the platform does on every sync: post what is new, then remember it. */
        suspend fun sync(at: Long): ReminderPlan {
            val plan = reminders.plan(at, "UTC")
            reminders.markShown(plan.now.map { it.key })
            return plan
        }
    }

    private fun device() = Device().apply { reminders.settings = ReminderSettings(enabled = true, billDueDays = 3, hour = 9) }

    private val rent = "bill-due:b1:2026-03-20"

    @Test
    fun noSecondNoticeAfterTheScheduledOne() =
        runTest {
            val device = device()
            device.snapshot = ReminderSnapshot("2026-03-10", bills = listOf(bill("b1", "2026-03-20")))
            assertEquals(listOf("$rent:3", "$rent:0"), device.sync(at("2026-03-10", 12)).scheduled.map { it.id })

            device.snapshot = device.snapshot.copy("2026-03-17", listOf(dueEvent("b1", "2026-03-20")))
            val leadDay = device.sync(at("2026-03-17", 10))
            assertEquals(emptyList(), leadDay.now)
            assertEquals(listOf("$rent:0"), leadDay.scheduled.map { it.id })

            device.snapshot = device.snapshot.copy("2026-03-20")
            val dueDay = device.sync(at("2026-03-20", 10))
            assertEquals(emptyList(), dueDay.now)
            assertEquals(emptyList(), dueDay.scheduled)
        }

    @Test
    fun theServerEventWaitsForTheScheduledNotice() =
        runTest {
            val device = device()
            device.snapshot =
                ReminderSnapshot("2026-03-17", listOf(dueEvent("b1", "2026-03-20")), listOf(bill("b1", "2026-03-20")))
            val before = device.sync(at("2026-03-17", 7))
            assertEquals(emptyList(), before.now)
            assertEquals(listOf("$rent:3", "$rent:0"), before.scheduled.map { it.id })
            assertEquals(emptyList(), before.due)

            val after = device.sync(at("2026-03-17", 10))
            assertEquals(emptyList(), after.now)
            assertEquals(listOf("$rent:0"), after.scheduled.map { it.id })
            // The system may still be about to run it: the platform must not cancel it.
            assertEquals(listOf("$rent:3"), after.due)
        }

    @Test
    fun aBillThatArrivesInsideTheLeadTimeIsAnnouncedOnce() =
        runTest {
            val device = device()
            device.snapshot =
                ReminderSnapshot("2026-03-18", listOf(dueEvent("b1", "2026-03-20")), listOf(bill("b1", "2026-03-20")))
            val first = device.sync(at("2026-03-18", 14))
            assertEquals(listOf(rent), first.now.map { it.key })
            assertEquals(listOf("$rent:0"), first.scheduled.map { it.id })
            assertEquals(emptyList(), device.sync(at("2026-03-18", 20)).now)

            device.reminders.settings = device.reminders.settings.copy(billDueDays = 1)
            val shorter = device.sync(at("2026-03-18", 21))
            assertEquals(emptyList(), shorter.now)
            assertEquals(listOf("$rent:0"), shorter.scheduled.map { it.id })
        }

    @Test
    fun aBillThatArrivesOnItsDueDayGetsOneNotice() =
        runTest {
            val snapshot =
                ReminderSnapshot("2026-03-20", listOf(dueEvent("b1", "2026-03-20")), listOf(bill("b1", "2026-03-20")))
            val early = device()
            early.snapshot = snapshot
            val morning = early.sync(at("2026-03-20", 7))
            assertEquals(emptyList(), morning.now)
            assertEquals(listOf("$rent:0"), morning.scheduled.map { it.id })
            assertEquals(emptyList(), early.sync(at("2026-03-20", 10)).now)

            val late = device()
            late.snapshot = snapshot
            val first = late.sync(at("2026-03-20", 10))
            assertEquals(listOf(rent), first.now.map { it.key })
            assertEquals(emptyList(), first.scheduled)
            late.reminders.settings = late.reminders.settings.copy(hour = 18)
            val later = late.sync(at("2026-03-20", 11))
            assertEquals(emptyList(), later.now)
            assertEquals(emptyList(), later.scheduled)
        }

    @Test
    fun aMovedDueDateIsRemindedAboutAgain() =
        runTest {
            val device = device()
            device.snapshot = ReminderSnapshot("2026-03-10", bills = listOf(bill("b1", "2026-03-20")))
            device.sync(at("2026-03-10", 12))
            device.snapshot =
                ReminderSnapshot("2026-03-18", listOf(dueEvent("b1", "2026-03-19")), listOf(bill("b1", "2026-03-19")))
            val plan = device.sync(at("2026-03-18", 10))
            assertEquals(listOf("bill-due:b1:2026-03-19"), plan.now.map { it.key })
            assertEquals(listOf("bill-due:b1:2026-03-19:0"), plan.scheduled.map { it.id })
            assertEquals(emptyList(), plan.due)
        }

    @Test
    fun aPaidBillIsDropped() =
        runTest {
            val device = device()
            device.snapshot = ReminderSnapshot("2026-03-10", bills = listOf(bill("b1", "2026-03-20")))
            device.sync(at("2026-03-10", 12))
            device.snapshot = ReminderSnapshot("2026-03-12")
            val paid = device.sync(at("2026-03-12", 12))
            assertEquals(emptyList(), paid.scheduled)
            assertEquals(emptyList(), paid.due)

            // The payment is undone: the cancelled notifications do not count as delivered.
            device.snapshot =
                ReminderSnapshot("2026-03-18", listOf(dueEvent("b1", "2026-03-20")), listOf(bill("b1", "2026-03-20")))
            assertEquals(listOf(rent), device.sync(at("2026-03-18", 12)).now.map { it.key })
        }

    @Test
    fun aLongerLeadTimeBeforeTheNoticeAnnouncesAtOnce() =
        runTest {
            val device = device()
            device.snapshot = ReminderSnapshot("2026-03-10", bills = listOf(bill("b1", "2026-03-20")))
            device.sync(at("2026-03-10", 12))
            device.reminders.settings = device.reminders.settings.copy(billDueDays = 14)
            device.snapshot = device.snapshot.copy(events = listOf(dueEvent("b1", "2026-03-20")))
            val plan = device.sync(at("2026-03-10", 13))
            assertEquals(listOf(rent), plan.now.map { it.key })
            assertEquals(listOf("$rent:0"), plan.scheduled.map { it.id })
        }

    @Test
    fun whatWasCancelledOrCouldNotBeShownStillGetsANotice() =
        runTest {
            val bills = listOf(bill("b1", "2026-03-20"))
            val dueSoon = ReminderSnapshot("2026-03-18", listOf(dueEvent("b1", "2026-03-20")), bills)

            val cancelled = device()
            cancelled.snapshot = ReminderSnapshot("2026-03-10", bills = bills)
            cancelled.sync(at("2026-03-10", 12))
            cancelled.reminders.forgetPending(at("2026-03-11", 12))
            cancelled.snapshot = dueSoon
            assertEquals(listOf(rent), cancelled.sync(at("2026-03-18", 12)).now.map { it.key })

            val switchedOff = device()
            switchedOff.snapshot = ReminderSnapshot("2026-03-10", bills = bills)
            switchedOff.sync(at("2026-03-10", 12))
            switchedOff.reminders.settings = switchedOff.reminders.settings.copy(enabled = false)
            switchedOff.sync(at("2026-03-11", 12))
            switchedOff.reminders.settings = switchedOff.reminders.settings.copy(enabled = true)
            switchedOff.snapshot = dueSoon
            assertEquals(listOf(rent), switchedOff.sync(at("2026-03-18", 12)).now.map { it.key })

            val refused = device()
            refused.snapshot = ReminderSnapshot("2026-03-10", bills = bills)
            refused.sync(at("2026-03-10", 12))
            refused.reminders.missed("$rent:3")
            refused.snapshot = dueSoon
            assertEquals(listOf(rent), refused.sync(at("2026-03-18", 12)).now.map { it.key })
        }

    @Test
    fun anUpdateDoesNotRepeatWhatTheOldVersionScheduled() =
        runTest {
            val device = Device()
            device.prefs.set("reminders.settings", """{"enabled":true,"billDueDays":3,"hour":9}""")
            // Changing a setting before the first check is not the same as switching reminders on.
            device.reminders.settings = device.reminders.settings.copy(billOverdue = true)
            device.snapshot =
                ReminderSnapshot(
                    "2026-03-18",
                    listOf(dueEvent("b1", "2026-03-20")),
                    listOf(bill("b1", "2026-03-20"), bill("b2", "2026-03-30")),
                )
            val first = device.sync(at("2026-03-18", 12))
            assertEquals(emptyList(), first.now)
            assertEquals(
                listOf("$rent:0", "bill-due:b2:2026-03-30:3", "bill-due:b2:2026-03-30:0"),
                first.scheduled.map { it.id },
            )
            assertEquals(emptyList(), device.sync(at("2026-03-19", 12)).now)
        }

    @Test
    fun aNoticeTheOldVersionShowedEarlyIsNotScheduledAgain() =
        runTest {
            val device = Device()
            device.prefs.set("reminders.settings", """{"enabled":true,"billDueDays":3,"hour":9}""")
            device.prefs.set("reminders.shown", """["$rent"]""")
            device.snapshot =
                ReminderSnapshot("2026-03-17", listOf(dueEvent("b1", "2026-03-20")), listOf(bill("b1", "2026-03-20")))
            val plan = device.sync(at("2026-03-17", 7))
            assertEquals(emptyList(), plan.now)
            assertEquals(listOf("$rent:0"), plan.scheduled.map { it.id })
        }

    @Test
    fun noNoticeSaysHowMuchWhileAmountsAreHidden() =
        runTest {
            val device = device()
            device.blurAmounts = true
            device.snapshot =
                ReminderSnapshot(
                    "2026-03-10",
                    events =
                        listOf(
                            ReminderEvent(
                                "bill-due:b2:2026-03-11",
                                "bill-due",
                                "Bill due soon",
                                "Example Supplier (CHF\u00A010.00) is due in 1 day (2026-03-11).",
                            ),
                            ReminderEvent(
                                "budget:x:2026-03:100",
                                "budget",
                                "Budget exceeded",
                                "Groceries: CHF\u00A0512.00 of CHF\u00A0500.00 spent in 2026-03.",
                            ),
                        ),
                    bills = listOf(bill("b1", "2026-03-20")),
                )
            val plan = device.sync(now)
            assertEquals(
                listOf(
                    "Example Supplier is due in 1 day (2026-03-11).",
                    "Groceries: CHF\u00A0••• of CHF\u00A0••• spent in 2026-03.",
                ),
                plan.now.map { it.body },
            )
            assertEquals(listOf(null, null), plan.scheduled.map { it.bill.remaining })
            assertTrue(device.sdk.hideAmounts)

            device.blurAmounts = false
            assertEquals(listOf<Long?>(1000, 1000), device.sync(now).scheduled.map { it.bill.remaining })
        }

    @Test
    fun noticesCarryTheIbanUnlessIbansAreHidden() =
        runTest {
            val device = device()
            device.overdueBills = 2
            val supplier = bill("b1", "2026-03-20").copy(creditorIban = "TEST IBAN 1")
            device.snapshot = ReminderSnapshot("2026-03-18", listOf(dueEvent("b1", "2026-03-20")), listOf(supplier))
            val plan = device.sync(at("2026-03-18", 14))
            assertEquals("TESTIBAN1", plan.now.single().creditorIban)
            assertEquals("Example Supplier", plan.now.single().billName)
            assertEquals(listOf<String?>("TESTIBAN1"), plan.scheduled.map { it.bill.creditorIban })
            assertEquals(listOf("b1"), plan.openBillIds)
            assertEquals(2, plan.overdueBills)

            device.ibanDisplay = "hidden"
            device.snapshot = device.snapshot.copy(events = listOf(dueEvent("b1", "2026-03-19")))
            val hidden = device.sync(at("2026-03-18", 15))
            assertNull(hidden.now.single().creditorIban)
            assertEquals(listOf<String?>(null), hidden.scheduled.map { it.bill.creditorIban })
        }

    @Test
    fun whichBillsAreOpenIsUnknownWhenTheServerWasNotAsked() =
        runTest {
            val device = Device()
            assertNull(device.sync(now).openBillIds)
        }

    @Test
    fun tomorrowIsTheReminderHourOfTheNextLocalDay() {
        fun tomorrow(
            from: String,
            hour: Int,
            zone: String,
        ): String {
            val at = tomorrowAt(Instant.parse(from).epochSeconds, hour, zone)
            return Instant.fromEpochSeconds(at).toString()
        }

        assertEquals("2026-03-11T09:00:00Z", tomorrow("2026-03-10T00:30:00Z", 9, "UTC"))
        // Already the 11th in Zurich.
        assertEquals("2026-03-12T08:00:00Z", tomorrow("2026-03-10T23:30:00Z", 9, "Europe/Zurich"))
        // The clocks move forward on 29 March and back on 25 October.
        assertEquals("2026-03-29T07:00:00Z", tomorrow("2026-03-28T11:00:00Z", 9, "Europe/Zurich"))
        assertEquals("2026-10-25T08:00:00Z", tomorrow("2026-10-24T10:00:00Z", 9, "Europe/Zurich"))
        // 02:00 does not exist on 29 March.
        assertEquals("2026-03-29T01:00:00Z", tomorrow("2026-03-28T11:00:00Z", 2, "Europe/Zurich"))
    }

    @Test
    fun showsOnlyWhatWasNotShownBefore() {
        val snapshot =
            ReminderSnapshot(
                events =
                    listOf(
                        ReminderEvent("bill-overdue:b1:2026-03-01", "bill-overdue", "Bill overdue", "…"),
                        ReminderEvent("budget:x:2026-03:100", "budget", "Budget exceeded", "…"),
                    ),
            )
        val plan = planFrom(snapshot, ReminderSettings(enabled = true), setOf("budget:x:2026-03:100"), emptyMap(), now, "UTC")
        assertEquals(listOf("bill-overdue:b1:2026-03-01"), plan.now.map { it.key })
        assertEquals("b1", plan.now.single().billId)
        assertEquals("bill-overdue", plan.now.single().kind)
    }

    @Test
    fun onlyBillNoticesPointToABill() {
        val snapshot = ReminderSnapshot(events = listOf(ReminderEvent("stale-import:a1:2026-01-01", "", "Account not imported", "…")))
        val notice = planFrom(snapshot, ReminderSettings(enabled = true), emptySet(), emptyMap(), now, "UTC").now.single()
        assertNull(notice.billId)
        assertEquals("stale-import", notice.kind)
    }

    @Test
    fun schedulesBeforeAndOnTheDueDateAtTheChosenHour() {
        val snapshot = ReminderSnapshot(bills = listOf(bill("b1", "2026-03-20")))
        val plan =
            planFrom(snapshot, ReminderSettings(enabled = true, billDueDays = 3, hour = 9), emptySet(), emptyMap(), now, "Europe/Zurich")
        assertEquals(listOf(3, 0), plan.scheduled.map { it.daysBefore })
        // 2026-03-17T09:00 in Zurich (UTC+1) is 08:00Z.
        assertEquals(1773734400L, plan.scheduled[0].fireAtEpochSeconds)
        assertEquals("bill-due:b1:2026-03-20:3", plan.scheduled[0].id)
        assertEquals(plan.scheduled[0].fireAtEpochSeconds + 3 * 86400, plan.scheduled[1].fireAtEpochSeconds)
    }

    @Test
    fun leavesOutWhatIsAlreadyPast() {
        val snapshot = ReminderSnapshot(bills = listOf(bill("soon", "2026-03-11"), bill("past", "2026-03-01")))
        val plan = planFrom(snapshot, ReminderSettings(enabled = true, billDueDays = 3), emptySet(), emptyMap(), now, "UTC")
        assertEquals(listOf("bill-due:soon:2026-03-11:0"), plan.scheduled.map { it.id })
    }

    @Test
    fun schedulesNothingWhenBillRemindersAreOffAndCapsTheRest() {
        val many = ReminderSnapshot(bills = (1..60).map { bill("b$it", "2026-04-${(it % 28 + 1).toString().padStart(2, '0')}") })
        assertTrue(
            planFrom(many, ReminderSettings(enabled = true, billDue = false), emptySet(), emptyMap(), now, "UTC").scheduled.isEmpty(),
        )
        val capped = planFrom(many, ReminderSettings(enabled = true), emptySet(), emptyMap(), now, "UTC").scheduled
        assertEquals(MAX_SCHEDULED, capped.size)
        assertEquals(capped.sortedBy { it.fireAtEpochSeconds }, capped)
    }

    @Test
    fun aBadDateOrZoneDoesNotBreakThePlan() {
        val snapshot = ReminderSnapshot(bills = listOf(bill("b1", "soon"), bill("b2", "2026-03-20")))
        val plan = planFrom(snapshot, ReminderSettings(enabled = true, billDueDays = 0), emptySet(), emptyMap(), now, "Nowhere/Land")
        assertEquals(listOf("bill-due:b2:2026-03-20:0"), plan.scheduled.map { it.id })
    }

    @Test
    fun asksForWhatIsOnAndForCancelDatesFromTheStart() =
        runTest {
            val asked = mutableListOf<String>()
            val prefs = MemoryStore().apply { set("server.url", "https://kept.example.org") }
            // Settings stored before the newer switches existed.
            prefs.set("reminders.settings", """{"enabled":true,"billDueDays":3,"hour":9}""")
            val sdk =
                KeptSdk(
                    MemoryStore().apply { set("session.token", "tok") },
                    prefs,
                    engine =
                        MockEngine { request ->
                            asked += request.url.encodedQuery
                            respond(
                                if (request.url.encodedPath.endsWith("/session")) {
                                    """{"user":{"id":"u1","username":"alice"}}"""
                                } else {
                                    "{}"
                                },
                                HttpStatusCode.OK,
                                headersOf(HttpHeaders.ContentType, "application/json"),
                            )
                        },
                )
            assertEquals(ReminderSettings(enabled = true), sdk.reminders.settings)
            sdk.reminders.plan(now, "UTC")
            assertEquals("billDueDays=3&billOverdue=true&cancelByDays=14", asked.first { "bill" in it })

            asked.clear()
            sdk.reminders.settings = sdk.reminders.settings.copy(lowBalance = true, pillar3a = true, cancelByDays = 30)
            sdk.reminders.plan(now, "UTC")
            assertEquals("billDueDays=3&billOverdue=true&lowBalance=true&pillar3a=true&cancelByDays=30", asked.first { "bill" in it })

            asked.clear()
            sdk.reminders.settings = ReminderSettings(enabled = true, cancelBy = false)
            sdk.reminders.plan(now, "UTC")
            assertEquals("billDueDays=3&billOverdue=true", asked.first { "bill" in it })
        }

    @Test
    fun settingsAndShownKeysAreStored() {
        val prefs = MemoryStore()
        val sdk =
            KeptSdk(
                MemoryStore(),
                prefs,
                engine =
                    io.ktor.client.engine.mock
                        .MockEngine { error("unused") },
            )
        assertEquals(ReminderSettings(), sdk.reminders.settings)
        sdk.reminders.settings = ReminderSettings(enabled = true, billDueDays = 7)
        assertEquals(7, sdk.reminders.settings.billDueDays)
        sdk.reminders.markShown(listOf("a", "b"))
        sdk.reminders.markShown(listOf("b", "c"))
        assertEquals("""["a","b","c"]""", prefs.values["reminders.shown"])
    }

    @Test
    fun remindersAreOfferedUntilAnswered() {
        val turnedDown = Device().sdk.reminders
        assertTrue(turnedDown.offerDue)
        turnedDown.answerOffer()
        assertFalse(turnedDown.offerDue)

        val switchedOn = Device().sdk.reminders
        switchedOn.settings = ReminderSettings(enabled = true)
        assertFalse(switchedOn.offerDue)
        switchedOn.settings = ReminderSettings(enabled = false)
        assertFalse(switchedOn.offerDue)
    }
}
