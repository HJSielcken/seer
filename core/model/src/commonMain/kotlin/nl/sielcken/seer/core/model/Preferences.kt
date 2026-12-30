package nl.sielcken.seer.core.model

/** What somebody can be allowed, in the order both apps list it. */
enum class PermissionInfo(val key: String, val label: String, val hint: String = "") {
    ADMIN(Permission.ADMIN, Strings.Users.admin),
    WATCH(Permission.WATCH, Strings.Users.watch, Strings.Users.watchHint),
    CAST(Permission.CAST, Strings.Users.castName, Strings.Users.castHint),
    STREAM(Permission.STREAM, Strings.Users.stream, Strings.Users.streamHint),
    REQUEST(Permission.REQUEST, Strings.Users.request),
    AUTO_APPROVE(Permission.AUTO_APPROVE, Strings.Users.autoApprove, Strings.Users.autoApproveHint),
    REQUESTS(Permission.REQUESTS, Strings.Users.manageRequests, Strings.Users.manageRequestsHint),
    LIBRARY(Permission.LIBRARY, Strings.Users.manageLibrary),
    DOWNLOADS(Permission.DOWNLOADS, Strings.Users.manageDownloads, Strings.Users.manageDownloadsHint),
    SETTINGS(Permission.SETTINGS, Strings.Users.manageSettings),
    USERS(Permission.USERS, Strings.Users.manageUsers),
    ;

    companion object {
        /** "Admin", or what somebody may do. */
        fun summary(u: User): String = if (u.admin) ADMIN.label
        else entries.filter { it.key in u.permissions }.joinToString(", ") { it.label }.ifEmpty { Strings.Users.noAccess }
    }
}

/** What seer can tell somebody about. [permission] is what it takes to get it. */
enum class NotifyInfo(val key: String, val label: String, val hint: String = "", val permission: String? = null) {
    REQUESTED("requested", Strings.Notify.requested, permission = Permission.REQUESTS),
    APPROVED("approved", Strings.Notify.approved),
    DECLINED("declined", Strings.Notify.declined),
    GRABBED("grabbed", Strings.Notify.grabbed),
    IMPORTED("imported", Strings.Notify.imported),
    FAILED("failed", Strings.Notify.failed),
    SUBTITLE("subtitle", Strings.Notify.subtitle),
    UPGRADED("upgraded", Strings.Notify.upgraded),
    BROKEN("broken", Strings.Notify.broken, Strings.Notify.brokenHint, Permission.SETTINGS),
    PROBLEM("problem", Strings.Notify.problem, permission = Permission.LIBRARY),
    ANSWERED("answered", Strings.Notify.answered),
    ;

    companion object {
        /** One that was chosen before stays, to be able to switch it off. */
        fun of(u: User): List<NotifyInfo> = entries.filter { it.permission == null || u.can(it.permission) || u.jellyfinAdmin || it.key in u.notifyEvents }

        /** What a webhook can be sent for: everything, with a name that is about anyone. */
        val forWebhooks: List<Pair<String, String>> = with(Strings.Notify) {
            listOf(
                "requested" to requested, "approved" to approved, "declined" to declined, "withdrawn" to withdrawn, "grabbed" to grabbed, "imported" to imported, "failed" to failed,
                "removed" to removed, "subtitle" to subtitle, "deleted" to deleted, "upgraded" to upgraded, "broken" to brokenBoth, "problem" to problem, "answered" to answered,
            )
        }
    }
}

/** The filters of the Users page. */
enum class UserFilter(val label: String, val fits: (User) -> Boolean) {
    EVERYONE(Strings.Users.everyone, { true }),
    ADMINS(Strings.Users.admins, { it.admin }),
    MEMBERS(Strings.Users.members, { !it.admin && !it.gone && !it.disabled }),
    NEVER(Strings.Users.never, { it.lastSeen == null }),
    OFF(Strings.Users.off, { it.gone || it.disabled }),
}
