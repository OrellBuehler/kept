package ch.orellbuehler.kept.model

import kotlinx.serialization.Serializable

/** The load result of `pension`, see src/lib/pension-types.ts. Amounts are CHF. */
@Serializable
data class PensionPage(
    /** The server's day, YYYY-MM-DD. */
    val today: String = "",
    val profile: PensionProfile = PensionProfile(),
    val accounts: List<PensionAccount> = emptyList(),
    /** All certificates, newest first. */
    val certificates: List<PensionCertificate> = emptyList(),
    /** Ids of the certificates the estimate is computed from. */
    val current: List<String> = emptyList(),
    /** Accounts the estimate leaves out although they are not archived. */
    val uncounted: List<PensionUncounted> = emptyList(),
    val pillar3a: PensionPillar3a = PensionPillar3a(),
    val spending: PensionSpending? = null,
    val ahv: PensionAhv? = null,
    val ages: List<Int> = emptyList(),
    /** The choice the server used for [projection]. */
    val scenario: PensionScenario = PensionScenario(),
    val projection: PensionProjection? = null,
    /** "certificate", "birthMonth", "ahv". */
    val missing: List<String> = emptyList(),
    /**
     * The cantons whose tax the server knows. Empty on a server before 0.11.0, which neither estimates
     * that tax nor reads certificates.
     */
    val cantons: List<PensionCanton> = emptyList(),
)

/** [town] is the main town, whose tax rates are used. */
@Serializable
data class PensionCanton(
    val code: String = "",
    val name: String = "",
    val town: String = "",
)

@Serializable
data class PensionProfile(
    val birthMonth: String? = null,
    /** "amount", "estimate", "none"; null until answered. */
    val ahvSource: String? = null,
    val ahvMonthly: Long? = null,
    val ahvIncome: Long? = null,
    val ahvMissingYears: Int = 0,
    val monthlySpending: Long? = null,
    /** The code of the canton, such as "BE". */
    val canton: String? = null,
    val married: Boolean? = null,
)

@Serializable
data class PensionAccount(
    val id: String = "",
    val name: String = "",
    val archived: Boolean = false,
)

/** [reason] is "empty" or "no_certificate"; a later server may name others. */
@Serializable
data class PensionUncounted(
    val name: String = "",
    val reason: String = "",
)

@Serializable
data class PensionPillar3a(
    val yearly: Long = 0,
)

@Serializable
data class PensionCertificate(
    val id: String = "",
    val accountId: String = "",
    val accountName: String = "",
    val asOf: String = "",
    val savings: Long = 0,
    val projected: Long = 0,
    val interestBps: Int = 0,
    val yearlyPension: Long? = null,
    val early: List<PensionEarly> = emptyList(),
    val maxBuyIn: Long? = null,
    val homeWithdrawal: Long? = null,
    val problem: String? = null,
)

@Serializable
data class PensionEarly(
    val age: Int = 0,
    val capital: Long = 0,
    val yearlyPension: Long? = null,
)

/** Monthly; [own] is true when the user typed it, false for the average of their payments. */
@Serializable
data class PensionSpending(
    val monthly: Long = 0,
    val own: Boolean = false,
)

@Serializable
data class PensionAhv(
    val monthly: Long = 0,
)

@Serializable
data class PensionScenario(
    val age: Int = 65,
    val lumpBps: Int = 0,
    val buyIn: Long = 0,
    val maxBuyIn: Long? = null,
)

@Serializable
data class PensionProjection(
    val phases: List<PensionPhase> = emptyList(),
    val lumpSum: Long = 0,
    val conversionBps: Int? = null,
    val warnings: List<String> = emptyList(),
    /** What pillar 3a pays out once. */
    val pillar3aCapital: Long = 0,
    /** Null without a canton, and when nothing is paid out once. */
    val lumpSumTax: PensionLumpSumTax? = null,
)

/** The tax on what is paid out once, with the rates of the year [ratesOf]. */
@Serializable
data class PensionLumpSumTax(
    val canton: PensionCanton = PensionCanton(),
    val married: Boolean = false,
    val ratesOf: Int = 0,
    /** By year. */
    val payouts: List<PensionPayout> = emptyList(),
    /** Less tax with pillar 3a paid out in an earlier year; 0 when not possible. */
    val savedApart: Long = 0,
)

/** What is paid out once within a calendar year. [cantonalTax] includes the municipality. */
@Serializable
data class PensionPayout(
    val year: Int = 0,
    val pensionFund: Long = 0,
    val pillar3a: Long = 0,
    val federalTax: Long = 0,
    val cantonalTax: Long = 0,
)

/** What a month brings from one start on. */
@Serializable
data class PensionPhase(
    val fromAge: Int = 0,
    val from: String = "",
    val ahv: Long = 0,
    val pensionFund: Long = 0,
    val lumpSum: Long = 0,
    val pillar3a: Long = 0,
    val total: Long = 0,
    val low: Long = 0,
    val high: Long = 0,
)

/** What `readCertificate` answers: the numbers it found in the PDF of a certificate, null for the others. */
@Serializable
data class PensionReadResult(
    val certificate: PensionReading = PensionReading(),
)

@Serializable
data class PensionReading(
    val asOf: String? = null,
    val savings: Long? = null,
    val projected: Long? = null,
    val interestBps: Int? = null,
    val yearlyPension: Long? = null,
    val maxBuyIn: Long? = null,
    val homeWithdrawal: Long? = null,
    val early: List<PensionEarly> = emptyList(),
)

/** What `saveCertificate` answers, as far as the app reads it. */
@Serializable
data class PensionSaveResult(
    val balanceKept: Boolean = false,
)
