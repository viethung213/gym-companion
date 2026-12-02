# Workout start: quyền sở hữu và gọi lại

## Hành vi

`StartWorkoutSession(plan_id)` tạo phiên mới chỉ sau khi Coaching xác nhận kế hoạch thuộc người dùng đang gọi và còn `PENDING`. Client nội bộ dùng hợp đồng Protobuf/Connect sinh sẵn, token ký ngắn hạn với role `User`, timeout 10 giây và transport có tracing. Token nội bộ không được đưa vào mobile.

Module nhận `GATEWAY_URL` và `INTERNAL_SECRET` từ cấu hình Core hiện có. Thiếu cấu hình làm module khởi tạo thất bại; thiếu validator hoặc transaction ở handler không cho tạo phiên mới. Lỗi đọc Coaching không được coi như kế hoạch hợp lệ.

Phiên cùng kế hoạch đang chạy được tiếp tục mà không gọi Coaching hoặc ghi thêm event. Kế hoạch khác đang chạy gây `FailedPrecondition`. Với phiên mới, kiểm tra Coaching nằm ngoài transaction. Sau đó PostgreSQL dùng advisory lock theo người dùng trong transaction, đọc lại phiên đang chạy và lịch sử của plan rồi ghi session/outbox cùng nhau.

- Hai start đồng thời cho cùng plan trả cùng một execution ID, một session và một event bắt đầu.
- Hai plan khác nhau của cùng người dùng chỉ có một start thành công.
- Plan có execution đã kết thúc không tạo execution mới, kể cả Coaching còn trả `PENDING` do cập nhật trễ.
- Execution `SCHEDULED` có sẵn được bắt đầu tại chỗ, giữ ID cũ.
- Lock tự nhả khi commit/rollback; gọi lock ngoài transaction bị từ chối.

## Mã lỗi RPC

| Trường hợp | Mã |
| --- | --- |
| Plan không có, không thuộc người gọi hoặc không còn pending | `NotFound` |
| Không kiểm tra được plan | `Unavailable` |
| Plan vẫn pending nhưng đã có execution kết thúc | `AlreadyExists` |
| Đang chạy plan khác | `FailedPrecondition` |

Không đổi schema Protobuf. Không dùng plan ID thay execution ID trong các RPC ghi set/kết thúc. `StartScheduledWorkoutSession` vẫn nhận execution ID, không phải plan ID.

## Kịch bản tự động

- Application: thiếu validator/transaction, lỗi kiểm tra, resume khi upstream mất, plan đã hoàn thành, reuse scheduled execution, lỗi lock/lịch sử và không ghi dữ liệu khi bị từ chối.
- Plan client qua HTTP thật với handler sinh từ contract: kiểm tra danh tính ký trong metadata, owned/foreign/wrong/completed/missing/forbidden/unavailable và thiếu secret.
- PostgreSQL: hai request cạnh tranh, session/outbox chỉ ghi một lần, từ chối plan đã kết thúc, reuse scheduled execution và rollback toàn bộ khi outbox lỗi. Lượt retry sau rollback chứng minh lock đã được nhả.
- E2E gRPC với module thật và fixture Coaching qua HTTP: plan của người khác/không có bị từ chối, không tạo lại plan đã kết thúc, resume trong lúc Coaching mất và chặn start mới lúc upstream mất. Kế hoạch trong fixture được cấp cho từng người dùng; không bỏ qua validator.
- Test cấu hình module và ánh xạ mã lỗi RPC.

Lệnh: `make lint`, `make test-module MODULE=workout_execution`, `make test-all`. Các target test cần Docker và được chạy ở snapshot riêng để không ghi đè `.env` của working repo. Cache biên dịch local có thể được giữ; cache kết quả test phải được xóa trước mỗi lượt khi dùng lại volume.

## Giới hạn triển khai

- Chưa rollout lên VPS hoặc nghiệm thu Android/web qua HTTPS thật.
- Chỉ ngăn execution mới qua start handler; không xóa hoặc sửa các bản ghi trùng lịch sử đã có. Không thêm unique constraint theo plan trên dữ liệu cũ.
- Giữ index một `IN_PROGRESS` cho mỗi người dùng hiện có. Không cần migration SQL mới cho bản sửa này; migration versioned-set trước đó vẫn là điều kiện triển khai mobile.
- Atomicity nằm trong Workout Execution. Trạng thái Coaching được đọc trước transaction, không có distributed transaction giữa hai bounded context.


## Arena giữ buổi tập hiện có — 02/12/2026

Khởi tạo Solo Tracking tiếp tục phiên của cùng plan; gặp plan khác thì trả lỗi `ErrActiveSessionAlreadyExists`, không abort/lưu lại phiên cũ hoặc phát event sẵn sàng cho lần khởi tạo bị từ chối. Participant tạm được dọn khi khởi tạo lỗi. PostgreSQL giữ index unique một `IN_PROGRESS` trên mỗi user, kể cả khi hai luồng cùng đọc chưa có phiên rồi cùng tạo; không cần migration mới.

Application test xác nhận phiên cũ còn nguyên, không có event và không giữ participant. PostgreSQL integration test dùng barrier buộc hai khởi tạo Arena đọc cùng trạng thái rỗng: đúng một lần thành công, lần còn lại nhận conflict; mở thêm plan khác vẫn không thay đổi hoặc tạo thêm buổi tập. Đây là bảo vệ dữ liệu Workout Execution; không tạo distributed transaction giữa Redis/phòng đấu và PostgreSQL, không thay thế nghiệm thu ghép trận trên thiết bị.

Bằng chứng local: `make SHELL=/bin/bash test-module MODULE=workout_execution` 508 pass; `make SHELL=/bin/bash test-all` 3108 pass sau khi xóa cache kết quả test; `make lint` qua đủ 19 linters. `buf lint proto` và `buf breaking proto --against <baseline>` pass. Lượt cuối dùng Go source trùng snapshot đã kiểm tra; chưa rollout VPS.
