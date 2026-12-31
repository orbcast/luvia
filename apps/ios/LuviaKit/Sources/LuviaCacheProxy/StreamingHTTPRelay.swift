import Foundation

/// Bridges `URLSessionDataDelegate` into a response header plus a chunked `AsyncThrowingStream<Data, Error>`.
///
/// Unlike `URLSession.data(for:)`, which waits for the entire segment or MP4 response before returning,
/// this relay yields headers immediately and forwards raw `Data` chunks as they arrive so `AVPlayer`
/// can start decoding while downloading.
final class StreamingHTTPRelay: NSObject, URLSessionDataDelegate, URLSessionTaskDelegate, @unchecked Sendable {
    private final class Pending: @unchecked Sendable {
        var task: URLSessionDataTask?
        var responseContinuation: CheckedContinuation<HTTPURLResponse, Error>?
        var bodyContinuation: AsyncThrowingStream<Data, Error>.Continuation?
    }

    private let allowPrivate: Bool
    private let lock = NSLock()
    private var pending: [Int: Pending] = [:]
    private var session: URLSession!

    init(configuration: URLSessionConfiguration, allowPrivate: Bool) {
        self.allowPrivate = allowPrivate
        super.init()
        self.session = URLSession(configuration: configuration, delegate: self, delegateQueue: nil)
    }

    func invalidate() {
        let tasks = lock.withLock { () -> [URLSessionDataTask] in
            let active = pending.values.compactMap(\.task)
            return active
        }
        for task in tasks {
            task.cancel()
        }
        session.invalidateAndCancel()
    }

    /// Starts the request and returns once HTTP response headers arrive.
    /// Cancelling the caller or finishing/breaking out of the returned body stream cancels the underlying task.
    func fetch(_ request: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<Data, Error>) {
        let task = session.dataTask(with: request)
        let taskID = task.taskIdentifier
        let slot = Pending()
        slot.task = task

        let stream = AsyncThrowingStream<Data, Error> { continuation in
            self.lock.withLock {
                slot.bodyContinuation = continuation
            }
            continuation.onTermination = { [weak self] _ in
                self?.cancelTask(id: taskID)
            }
        }

        lock.withLock {
            pending[taskID] = slot
        }

        do {
            let http = try await withTaskCancellationHandler {
                try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<HTTPURLResponse, Error>) in
                    let resumeNow = self.lock.withLock { () -> Bool in
                        guard self.pending[taskID] === slot else { return false }
                        slot.responseContinuation = continuation
                        return true
                    }
                    if resumeNow {
                        task.resume()
                    } else {
                        continuation.resume(throwing: CancellationError())
                    }
                }
            } onCancel: {
                self.cancelTask(id: taskID)
            }
            return (http, stream)
        } catch {
            cancelTask(id: taskID)
            throw error
        }
    }

    private func cancelTask(id: Int) {
        let task = lock.withLock { () -> URLSessionDataTask? in
            pending[id]?.task
        }
        task?.cancel()
    }

    // MARK: - URLSessionTaskDelegate

    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        completionHandler(
            ProxyGuard.sanitizeRedirectRequest(
                response: response,
                newRequest: request,
                allowPrivate: allowPrivate
            )
        )
    }

    // MARK: - URLSessionDataDelegate

    func urlSession(
        _ session: URLSession,
        dataTask: URLSessionDataTask,
        didReceive response: URLResponse,
        completionHandler: @escaping (URLSession.ResponseDisposition) -> Void
    ) {
        let (continuation, bodyContinuation) = lock.withLock { () -> (CheckedContinuation<HTTPURLResponse, Error>?, AsyncThrowingStream<Data, Error>.Continuation?) in
            guard let slot = pending[dataTask.taskIdentifier] else { return (nil, nil) }
            let held = slot.responseContinuation
            slot.responseContinuation = nil
            return (held, slot.bodyContinuation)
        }

        guard let http = response as? HTTPURLResponse else {
            continuation?.resume(throwing: URLError(.badServerResponse))
            bodyContinuation?.finish(throwing: URLError(.badServerResponse))
            completionHandler(.cancel)
            return
        }

        continuation?.resume(returning: http)
        completionHandler(.allow)
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        let bodyContinuation = lock.withLock { pending[dataTask.taskIdentifier]?.bodyContinuation }
        bodyContinuation?.yield(data)
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        let (responseContinuation, bodyContinuation) = lock.withLock { () -> (CheckedContinuation<HTTPURLResponse, Error>?, AsyncThrowingStream<Data, Error>.Continuation?) in
            guard let slot = pending.removeValue(forKey: task.taskIdentifier) else { return (nil, nil) }
            let held = slot.responseContinuation
            slot.responseContinuation = nil
            let body = slot.bodyContinuation
            slot.bodyContinuation = nil
            return (held, body)
        }

        if let responseContinuation {
            responseContinuation.resume(throwing: error ?? URLError(.badServerResponse))
            bodyContinuation?.finish()
            return
        }
        bodyContinuation?.finish(throwing: error)
    }
}
