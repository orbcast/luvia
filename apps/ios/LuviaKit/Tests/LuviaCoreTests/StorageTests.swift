import Foundation
import LuviaCore
import Testing

@Suite("Local Storage JSON v1 Compatibility")
struct StorageTests {
    @Test("LibraryStore writes desktop-compatible v1 JSON and clamps progress")
    func libraryStoreRoundTrip() async throws {
        let tempDir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-lib-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: tempDir) }
        let fileURL = tempDir.appendingPathComponent("library.json")

        let ref = MediaRef(source: "kanju", id: "show-1")
        let ep = Episode(media: ref, id: "ep-2", number: 2, title: "Second", payload: "tok-2")
        let store = try LibraryStore(fileURL: fileURL)
        try await store.recordProgress(WatchProgress(
            media: ref,
            title: "Sample",
            posterURL: "https://cdn.example/p.jpg",
            episode: ep,
            positionSeconds: 999,
            durationSeconds: 120
        ))
        try await store.follow(FollowEntry(media: ref, title: "Sample"))

        // Verify desktop Go struct keys ("Source", "ID", "positionMs", "durationMs").
        let raw = try Data(contentsOf: fileURL)
        let json = try JSONValue.parse(raw)
        let firstContinue = try #require(json.objectValue?["continues"]?.arrayValue?.first?.objectValue)
        #expect(firstContinue["media"]?.objectValue?["Source"]?.stringValue == "kanju")
        #expect(firstContinue["media"]?.objectValue?["ID"]?.stringValue == "show-1")
        #expect(firstContinue["positionMs"]?.intValue == 120_000)
        #expect(firstContinue["durationMs"]?.intValue == 120_000)

        let reopened = try LibraryStore(fileURL: fileURL)
        let snapshot = await reopened.snapshot()
        #expect(snapshot.continues.count == 1)
        #expect(snapshot.follows.count == 1)
        #expect(snapshot.continues[0].positionSeconds == 120)
        #expect(snapshot.continues[0].remainingSeconds == 0)
        #expect(snapshot.continues[0].card.title == "Sample")
        #expect(snapshot.follows[0].card.title == "Sample")
        #expect(await reopened.progress(for: ref)?.positionSeconds == 120)
        #expect(await reopened.isFollowing(ref) == true)

        // Forget progress, unfollow and validate empty/negative/version guards.
        try await reopened.forgetProgress(for: ref)
        try await reopened.unfollow(ref)
        #expect(await reopened.progress(for: ref) == nil)
        #expect(await reopened.isFollowing(ref) == false)

        try await reopened.recordProgress(WatchProgress(
            media: ref,
            episode: ep,
            positionSeconds: -10,
            durationSeconds: 100
        ))
        #expect(await reopened.progress(for: ref)?.positionSeconds == 0)

        let emptyRef = MediaRef(source: "", id: "")
        await #expect(throws: (any Error).self) {
            try await reopened.recordProgress(WatchProgress(media: emptyRef, episode: ep, positionSeconds: 10))
        }
        await #expect(throws: (any Error).self) {
            try await reopened.follow(FollowEntry(media: emptyRef))
        }

        let badVersionURL = tempDir.appendingPathComponent("bad-version.json")
        try Data(#"{"version":99}"#.utf8).write(to: badVersionURL)
        #expect(throws: (any Error).self) {
            try LibraryStore(fileURL: badVersionURL)
        }
    }

    @Test("WatchLogStore tolerates corrupt file and persists entries")
    func watchLogRoundTripAndCorruption() async throws {
        let tempDir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-watch-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: tempDir) }
        try FileManager.default.createDirectory(at: tempDir, withIntermediateDirectories: true)
        let fileURL = tempDir.appendingPathComponent("watchlog.json")

        try Data("not-json".utf8).write(to: fileURL)
        let log = WatchLogStore(fileURL: fileURL)
        let ref = MediaRef(source: "kanju", id: "show-1")
        #expect(await log.seen(for: ref).isEmpty)

        let key = EpisodeParser.key(ep: 3, part: .top, kind: .pure)
        let changed = try await log.record(ref: ref, key: key, durationSeconds: 240, finished: true)
        #expect(changed == true)
        let redundant = try await log.record(ref: ref, key: key, durationSeconds: 240, finished: true)
        #expect(redundant == false)

        let reopened = WatchLogStore(fileURL: fileURL)
        let entry = try #require(await reopened.seen(for: ref)[key])
        #expect(entry.durationSeconds == 240)
        #expect(entry.finished == true)
    }
}
