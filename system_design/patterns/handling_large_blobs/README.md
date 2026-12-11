# Handling large blobs

[Back to common patterns](../README.md)

Use this pattern when photos, videos, or other large files dominate request duration, bandwidth, or storage. Let the application authorize transfers and track file state. Let object storage handle the bytes and use a CDN when repeated downloads justify edge caching.

## Key solutions

1. **Create an upload session.** Authenticate the owner, check quotas, assign a storage key, and write a metadata record with a `PENDING` status. Include a file ID, owner, expected size, expiry, and the storage key. Keep the bucket private. Issue a short-lived presigned URL scoped to the requested operation and key. The client can request a fresh URL for the same active session if it expires partway through a multipart upload. Treat signed URLs as credentials because anyone holding one can use it while valid. [Amazon S3 presigned URLs](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html)
2. **Choose the transfer method by size and failure cost.** Use a single upload for small files. For large files, save the multipart upload ID, track acknowledged parts, and retry individual failed parts. Keep part concurrency bounded so one client cannot exhaust its connections or bandwidth. Complete the upload after every required part succeeds, and abort abandoned sessions to reclaim stored parts. [Amazon S3 multipart uploads](https://docs.aws.amazon.com/AmazonS3/latest/userguide/mpuoverview.html)
3. **Verify and publish a specific object.** A completion API or storage event triggers verification against the expected key, size, and checksum when required. Persist the verified version or enforce write-once object keys so later transfers cannot change the bytes behind a `READY` record. Apply a conditional status transition so duplicate completion requests are safe. If authorizing public access requires content validation or scanning, keep the object private until that check passes. Storage events can arrive more than once, so key downstream processing to the verified object version or immutable key. [Amazon S3 event notifications](https://docs.aws.amazon.com/AmazonS3/latest/userguide/EventNotifications.html)
4. **Serve downloads from storage or a CDN.** Use a presigned read URL for infrequently accessed private files. For popular files, cache versioned paths at the edge. Private content requires access enforcement at the CDN or object store. For clients that seek or resume downloads, support byte-range requests where the delivery path allows them.

## Key trade-offs

| Decision | Benefit | Cost or failure mode |
| --- | --- | --- |
| Stream bytes through the API | Centralized control over every transfer and access check | API connections and network carry each file. Every byte crosses an additional hop. |
| Upload directly to object storage | API load depends mainly on metadata requests | The client handles upload-session state. Verification and cleanup span two stores. |
| Increase multipart part size | Fewer requests and less part tracking | Each failed part may require more retransmitted bytes. |
| Keep signed URLs short-lived | Limits the lifetime of a leaked URL | A part upload or resumed download that starts after expiry needs a fresh URL. |
| Cache at the CDN | Lower origin load and shorter download paths | Cache expiry, object replacement, and access revocation need explicit policies. |

## Worked example

A video service expects 200 uploads per minute at a peak-hour average size of 500 MB. That is roughly `200 × 500 MB / 60 = 1.67 GB/s` or `13.3 Gb/s` of raw inbound traffic. Direct uploads move that bandwidth off the application tier. With 16 MB parts, a 500 MB file takes about 32 part uploads. A failed part can be retried with at most 16 MB of payload for that part.

The client calls `POST /uploads`, gets a file ID and multipart instructions, and transfers the parts directly. Finalization verifies the completed object and records an immutable source reference. A background job produces playback renditions, which the service publishes at versioned CDN paths. See [Long-running tasks](../long_running_tasks/README.md) for worker design.

If the connection drops during a part upload, the client retries that part using the active upload ID. Capture each acknowledged part number and ETag for finalization. If object creation succeeds and the metadata update fails, a retry or reconciliation job checks the same object and completes the pending record. After the session deadline, conditionally expire stale metadata and clean up unmatched objects and incomplete uploads. Track upload completion rate, expired sessions, orphaned bytes, and CDN origin traffic.

## Key discussion questions

- Who can upload and download the file, and how long can a previously issued URL grant access?
- What storage evidence is enough to mark a file `READY`? Which checks need the bytes themselves?
- Can a repeated upload or completion event overwrite an existing version or schedule the same job twice?
- How do you tell a slow upload from an abandoned one, and who reclaims each type of leftover storage?

## Recommended videos

Approximate views from public listings checked on 9 December 2026.

- **End-to-end storage design.** Follow the Dropbox case from 27:33 for large-file uploads, resuming failed transfers, and file sync. Hello Interview, about 420K views. [Design Dropbox or Google Drive](https://www.youtube.com/watch?v=_UZ1ngy-kOI&t=1653s)
- **Presigned URLs in code.** Watch from 8:57 for an example of generating a signed URL and uploading directly to S3. Milan Jovanović, about 46K views. [Amazon S3 Presigned URLs Uploads and Downloads Tutorial](https://www.youtube.com/watch?v=V2arOZ72d6M&t=537s)
- **Multipart upload in code.** Shows the server-side signing and client-side transfer of individual parts for a large S3 upload. Chandan Maurya, about 11K views. [Upload Large file on AWS S3 using Multipart and Pre-signed URL](https://www.youtube.com/watch?v=dfxXEQxJPzI)

## Further reading

- Review storage-side conditions for keeping object keys immutable. [Amazon S3 conditional writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes.html)
