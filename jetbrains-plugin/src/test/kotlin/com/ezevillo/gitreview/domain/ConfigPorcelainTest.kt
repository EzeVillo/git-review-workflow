package com.ezevillo.gitreview.domain

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class ConfigPorcelainTest {
    @Test
    fun parseFull() {
        val out = """
            config	base	main
            config	remote	origin
            candidate	feature	remote	1
            candidate	feature	local	0
            remote-candidate	origin	1
            delta	feature	abc	remote
            offer	walk	recommended
            offer	step	available
        """.trimIndent()
        val r = parseConfigPorcelain(out)
        assertEquals("main", r.config.base)
        assertEquals("origin", r.config.remote)
        assertEquals(2, r.candidates.size)
        assertEquals(1, r.remotes.size)
        assertEquals(1, r.deltas?.size)
        assertEquals(2, r.offers?.size)
        assertEquals("abc", deltaForSource(r.deltas, "remote")?.tip)
        assertNull(deltaForSource(r.deltas, "local"))
    }

    @Test
    fun draftOffersParseAndOrder() {
        val out = """
            config	remote	origin
            offer	draft	available
            offer	step	available
            offer	whole	available
        """.trimIndent()
        val r = parseConfigPorcelain(out)
        assertEquals(
            listOf(OfferId.DRAFT, OfferId.STEP, OfferId.WHOLE),
            r.offers?.map { it.id },
        )
        val items = buildLayoutItems(r.offers)
        assertEquals(listOf("Build a reading order first", "Commit by commit", "Whole diff"), items.map { it.label })
        assertEquals(DraftStep.CREATE, items[0].draft)
        assertEquals(ReviewLayout.WALK, items[0].layout)
        assertNull(items[1].draft)
    }

    @Test
    fun draftResumeSitsBehindWalkRecommended() {
        val out = """
            config	remote	origin
            offer	walk	recommended
            offer	draft-resume	available
            offer	step	available
        """.trimIndent()
        val items = buildLayoutItems(parseConfigPorcelain(out).offers)
        assertEquals(
            listOf("Walkthrough (recommended)", "Finish the reading order you started", "Commit by commit"),
            items.map { it.label },
        )
        assertNull(items[0].draft)
        assertEquals(DraftStep.RESUME, items[1].draft)
        assertEquals("pick up the one you left half-written", items[1].description)
    }

    @Test
    fun eachDraftPathCarriesItsOwnCopyAndStep() {
        // Resume y update son excluyentes: resume termina lo empezado, update reconcilia
        // con lo que el PR movió. No decidir esto mirando el `state` del registro draft:
        // contesta "¿ya se leyó?", no "¿sigue cubriendo el rango?".
        val resume = buildLayoutItems(listOf(ReadingOffer(OfferId.DRAFT_RESUME, OfferRank.AVAILABLE)))
        assertEquals("Finish the reading order you started", resume[0].label)
        assertEquals("pick up the one you left half-written", resume[0].description)
        assertEquals(DraftStep.RESUME, resume[0].draft)
        assertEquals(ReviewLayout.WALK, resume[0].layout)

        val update = buildLayoutItems(listOf(ReadingOffer(OfferId.DRAFT_UPDATE, OfferRank.AVAILABLE)))
        assertEquals("Update the reading order you wrote", update[0].label)
        assertEquals(
            "the PR moved on; keeps the whys whose files are still in range",
            update[0].description,
        )
        assertEquals(DraftStep.UPDATE, update[0].draft)
        assertEquals(ReviewLayout.WALK, update[0].layout)
    }

    @Test
    fun draftUpdateSitsBesideWalkRecommended() {
        val items = buildLayoutItems(
            listOf(
                ReadingOffer(OfferId.DRAFT_UPDATE, OfferRank.AVAILABLE),
                ReadingOffer(OfferId.WALK, OfferRank.RECOMMENDED),
                ReadingOffer(OfferId.WHOLE, OfferRank.AVAILABLE),
            ),
        )
        assertEquals(listOf(null, DraftStep.UPDATE, null), items.map { it.draft })
        assertEquals("Walkthrough (recommended)", items[0].label)
    }

    @Test
    fun unknownOfferIdsAreStillDropped() {
        val out = """
            config	remote	origin
            offer	drafts	available
            offer	draft_resume	available
            offer	draft	available
        """.trimIndent()
        assertEquals(listOf(OfferId.DRAFT), parseConfigPorcelain(out).offers?.map { it.id })
    }

    @Test
    fun remoteDefaultsToOrigin() {
        val r = parseConfigPorcelain("")
        assertEquals("origin", r.config.remote)
        assertNull(r.config.base)
    }

    @Test
    fun branchPickerCollapsesOriginsAndPutsCurrentFirst() {
        val candidates = listOf(
            CandidateBranch("main", "remote", current = false),
            CandidateBranch("feature/checkout", "remote", current = false),
            CandidateBranch("feature/checkout", "local", current = true),
            CandidateBranch("develop", "local", current = false),
        )
        val items = branchPickerItems(candidates)
        assertEquals(
            listOf("feature/checkout", "develop", "main"),
            items.map { it.name },
        )
        assertEquals(true, items[0].current)
        assertEquals(
            listOf("feature/checkout  (current)", "develop", "main"),
            items.map { branchPickerLabel(it) },
        )
    }

    @Test
    fun branchPickerEmptyWhenNoCandidates() {
        assertEquals(emptyList<CandidateBranch>(), branchPickerItems(emptyList()))
    }

    // --- registros draft --------------------------------------------------

    @Test
    fun draftRecordsParseTheirSevenFields() {
        val out = """
            config	remote	origin
            draft	feature/checkout	/repo/.git/review-walkthrough/feature/checkout.md	3	9	local	delta
        """.trimIndent()
        assertEquals(
            listOf(
                DraftRecord(
                    src = "feature/checkout",
                    path = "/repo/.git/review-walkthrough/feature/checkout.md",
                    annotated = 3,
                    total = 9,
                    source = DraftSource.LOCAL,
                    range = DraftRange.DELTA,
                    state = DraftState.FRESH,
                ),
            ),
            parseConfigPorcelain(out).drafts,
        )
    }

    @Test
    fun withoutDraftRecordsTheListIsEmptyNeverNull() {
        assertEquals(emptyList<DraftRecord>(), parseConfigPorcelain("config\tremote\torigin\n").drafts)
    }

    @Test
    fun draftRecordsKeepTheCliOrder() {
        val out = """
            draft	feature/telemetry	/repo/.git/review-walkthrough/feature/telemetry.md	0	5	remote	full
            draft	feature/checkout	/repo/.git/review-walkthrough/feature/checkout.md	3	9	local	delta
        """.trimIndent()
        assertEquals(
            listOf("feature/telemetry", "feature/checkout"),
            parseConfigPorcelain(out).drafts.map { it.src },
        )
    }

    @Test
    fun anUnknownSourceOrRangeReadsAsUnknown() {
        // Es lo que la CLI emite cuando el bloque de instrucciones se borró a mano, y
        // también lo único honesto ante un valor que agregue una CLI más nueva: en los
        // dos casos este cliente no puede replicar los flags.
        val out = "draft\tfeature/x\t/repo/.git/review-walkthrough/feature/x.md\t0\t2\tunknown\tunknown"
        val draft = parseConfigPorcelain(out).drafts.single()
        assertEquals(DraftSource.UNKNOWN, draft.source)
        assertEquals(DraftRange.UNKNOWN, draft.range)
    }

    @Test
    fun aMalformedDraftRecordIsIgnoredWhole() {
        // Media fila de progreso sería peor que ninguna: un total que no es un
        // entero no se puede dibujar como "3/N" sin inventar el N.
        val out = """
            draft	feature/x	/repo/.git/review-walkthrough/feature/x.md	many	2	remote	full
            draft		/repo/.git/review-walkthrough/feature/y.md	0	2	remote	full
            draft	feature/z
            draft	feature/ok	/repo/.git/review-walkthrough/feature/ok.md	1	2	remote	full
        """.trimIndent()
        assertEquals(listOf("feature/ok"), parseConfigPorcelain(out).drafts.map { it.src })
    }

    @Test
    fun aProgressThatIsNotANonNegativeIntegerInvalidatesTheRecord() {
        // La regla es la misma en los tres clientes: la CLI cuenta con awk y emite
        // siempre dígitos, así que un signo o un espacio es un registro que este
        // cliente no entendió. Aceptar acá lo que otro cliente rechaza dibujaría la
        // misma línea como fila en dos paneles y en el tercero no.
        for (bad in listOf("-3", "+3", " 3", "3 ", "3.0", "", "0x2")) {
            val path = "/repo/.git/review-walkthrough/feature/x.md"
            assertEquals(
                emptyList<DraftRecord>(),
                parseConfigPorcelain("draft\tfeature/x\t$path\t$bad\t9\tremote\tfull").drafts,
                "annotated=<$bad>",
            )
            assertEquals(
                emptyList<DraftRecord>(),
                parseConfigPorcelain("draft\tfeature/x\t$path\t0\t$bad\tremote\tfull").drafts,
                "total=<$bad>",
            )
        }
    }

    @Test
    fun theWalkthroughRowCarriesTheBranchItAnnotates() {
        // It is WHAT THE ROW IS CALLED in the panel, so losing it here means a row
        // that says "Walkthrough" under a section already called that.
        val r = parseConfigPorcelain("walkthrough\tstale\t/repo/.review/walkthrough.md\t1\t2\tfeature/x").walkthrough
        assertEquals("feature/x", r?.branch)
    }

    @Test
    fun aDetachedHeadOmitsTheBranchAndTheRowStays() {
        // The CLI OMITS the field, never blanks it: the file and both verbs work
        // there and the only thing without an answer is the name.
        val r = parseConfigPorcelain("walkthrough\tstale\t/repo/.review/walkthrough.md\t1\t2").walkthrough
        assertEquals(WalkthroughState.STALE, r?.state)
        assertEquals(null, r?.branch)
    }

    @Test
    fun compareListsTagsWithTheirExactRef() {
        val items = compareTagItems("compare-sources\t1\ncompare-source\tv1.0\tlocal\t-\trefs/heads/v1.0\r\ncompare-tag\tv1.10\trefs/tags/v1.10\r\ncompare-tag\tv1.0\trefs/tags/v1.0\n")
        assertEquals(listOf(CompareRevisionItem("v1.10 (tag)", "refs/tags/v1.10"), CompareRevisionItem("v1.0 (tag)", "refs/tags/v1.0")), items)
    }

    @Test
    fun compareUsesExactRefsWithoutCollapsingNamespaces() {
        val r = parseConfigPorcelain(listOf(
            "candidate-ref\tfeature\tremote\trefs/remotes/upstream/feature",
            "candidate\tfeature\tlocal\t1", "candidate\tfeature\tremote\t0",
            "candidate-ref\tfeature\tlocal\trefs/heads/feature",
        ).joinToString("\n"))
        assertEquals(listOf("refs/heads/feature", "refs/remotes/upstream/feature"), compareRevisionItems(r.candidates).map { it.value })
        assertEquals(listOf("feature · local", "upstream/feature · remote"), compareRevisionItems(r.candidates).map { it.label })
        assertEquals(1, branchPickerItems(r.candidates).size)
        assertEquals(emptyList<CompareRevisionItem>(), compareRevisionItems(listOf(CandidateBranch("feature", "remote", false))))
    }
}
