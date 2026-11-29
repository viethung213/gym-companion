# UC-04 Adaptive Review Cycle

> Nguồn: [BRD](../NGHIEP_VU_COT_LOI_BABOK.md) · [Bounded Context](../02_bounded_context.md) · [Tactical Design](../03_ddd_tactical_design.md)

**Actor**: `User` (người tập) · `System` (AI Coach / AI Camera / AI Nutrition)  
**Format mỗi Use Case**: Precondition → Main Flow → Alternative Flow → Error / Edge Cases → Postcondition → Domain Events

---

### UC-04.1 EvaluateWeeklyAdaptiveCycle

| | |
|---|---|
| **Actor** | System (AI Coach) |
| **Precondition** | Hoàn thành 1 tuần tập (hoặc cuối chu kỳ 4 tuần). |

**Main Flow**
1. System tính Tỷ lệ hoàn thành Set ($SCR = \frac{\text{Số Set thực tế}}{\text{Số Set giao}} \times 100\%$) và Độ lệch mệt mỏi ($\Delta RPE = RPE_{\text{Thực tế}} - RPE_{\text{Target}}$).
2. System áp dụng quy tắc thích ứng định kỳ [BR-AC-04](../NGHIEP_VU_COT_LOI_BABOK.md#L139):
   - **Tăng tải lũy tiến** ($SCR \ge 80\%$ và $-1 \le \Delta RPE \le +1$): Tự động tăng tải cho các buổi còn lại theo **double progression** (do hệ thống tính, không do AI): bài có tạ tăng rep trong dải của số rep đã kê (kê ≤ 6 rep: dải 4–6, +1 rep/tuần; 7–12 rep: dải 8–12; ≥ 13 rep: dải 15–20; +2 rep/tuần); chạm đỉnh dải thì lên đúng một nấc tạ (tạ đơn/kettlebell 2 kg; tạ đòn/EZ/máy/cáp 2,5 kg) và rep về đáy dải. Dải theo số rep coach đã kê cho mục tiêu, các dải không chồng nhau nên bài không bao giờ rời dải của nó: bài 5 rep nặng vẫn là bài nặng, bài nhẹ 15 rep phải lên 20 rep mới tăng tạ. Không vượt +30% PR (BR-AC-02), không vượt 1,5× cân nặng khi chưa có PR, không vượt 300 kg (BR-AC-13); nếu không đọc được PR thì giữ tạ, chỉ tăng rep. Bài tự trọng +2 rep (tối đa 20), bài giữ +5 giây (tối đa 90). Không tăng: tuần DELOAD, buổi recovery, bài đang bị giới hạn vì chấn thương.
   - **Quản lý mệt mỏi & Deload** (3 buổi có $RPE_{\text{Thực tế}} \ge \min(RPE_{\text{Target cao nhất của buổi}} + 1,\ 10)$ hoặc $\Delta RPE \ge +2.0$): Tự động kích hoạt Deload (hệ thống tự cắt 30% số set chính, tối thiểu 1 set/bài, và AI giảm 10% tạ). Buổi thuộc tuần DELOAD chỉ giảm tạ, không cắt thêm set.
   - **Thích ứng linh hoạt** ($50\% \le SCR < 80\%$): Giữ nguyên mức tạ, điều chỉnh rep/set nếu cần, gợi ý tăng buổi tập/tuần nếu user đồng ý.
3. System cập nhật `prescription` bài tập của các `SessionPlan` tuần kế tiếp, phát `RoadmapAdjusted`.

**Alternative Flow**
- A1: User từ chối giảm số buổi tập khi $SCR < 50\%$ ➔ System giữ nguyên cấu trúc số buổi cũ, nhưng tự động chuyển sang giáo án Express 30 phút để hỗ trợ hoàn thành.

**Error / Edge Cases**
- E1: $SCR < 50\%$ và user không phản hồi sau 48h ➔ Tự áp dụng phương án chuyển sang giáo án Express 30 phút.

**Postcondition**: Giáo án tuần kế tiếp được cập nhật thích ứng theo $SCR$ và $\Delta RPE$.  
> *`AdaptiveCoachEngine.EvaluateWeeklyCycle()` đọc `RoadmapRepository` và `WorkoutSessionRepository`.*

**Domain Events**: `RoadmapAdjusted`

---

### UC-04.2 DetectSignalB1 — Bỏ tập liên tiếp

| | |
|---|---|
| **Actor** | System (AI Coach), User |
| **Precondition** | 3 buổi theo lịch (`COACH_SCHEDULED`) gần nhất đã qua đều bị lỡ: `SKIPPED`, `ABORTED` không vì đau, hoặc `PENDING` đã qua ngày (buổi dừng vì đau không tính). User không có đề xuất check-in nào đang chờ (một đề xuất B2 đang chờ được rút lại để nhường B1), và đã hoàn thành ít nhất 1 buổi kể từ đề xuất B1 trước. Trong 7 ngày tới có ít nhất 1 buổi training chưa tập, không thuộc tuần `DELOAD`. |

**Main Flow**
1. `RoadmapLifecycleWorker` kiểm tra Signal B1 (tối đa 1 lần/user/ngày).
2. System tạo đề xuất check-in B1 (không có hạn), hiện thẻ trên Home và gửi 1 push. Lời nhắn theo `coach_style`.
3. User chọn:
   - **"Lên lại lịch giúp tôi"** → System giảm tải ngay, bằng code (không gọi AI, không đổi bài), các buổi training chưa tập trong 7 ngày tới, trừ tuần `DELOAD`:
     - tổng set chính còn tối đa 70%, cắt từ bài nhiều set nhất, mỗi bài tối thiểu 1 set;
     - tạ −10%, làm tròn xuống theo nấc tạ của dụng cụ;
     - RPE mục tiêu về mức thấp nhất của pha.

     Các buổi đã lỡ giữ nguyên trạng thái. Tăng tải ở review tuần bỏ qua các buổi vừa giảm.
   - **"Giữ nguyên"** (hoặc đóng thẻ) → không đổi gì.

**Error / Edge Cases**
- E1: User không trả lời → thẻ vẫn nằm trên Home, không gửi nhắc. Nếu user hoàn thành 1 buổi bất kỳ trước khi trả lời → đề xuất tự rút lại (`WITHDRAWN`, ẩn khỏi Home ngay), lịch giữ nguyên.
- E2: User sửa hồ sơ khi đề xuất còn chờ → lịch được soạn lại theo hồ sơ mới; mức giảm tải không được giữ.

**Postcondition**: Lịch chỉ đổi khi user đồng ý.

**Domain Events**: `CheckInProposed`, `RoadmapAdjusted` (khi đã giảm tải)

---

### UC-04.3 DetectSignalB2 — Kẹt lịch cố định

| | |
|---|---|
| **Actor** | System (AI Coach), User |
| **Precondition** | 3 buổi theo lịch gần nhất của cùng một slot (thứ + giờ), mỗi buổi cách nhau đúng 7 ngày, đều bị lỡ (định nghĩa như UC-04.2). Slot đó (nhận diện theo thứ + giờ bắt đầu) vẫn còn trong hồ sơ và chưa từng bị user từ chối. User không có đề xuất check-in nào đang chờ và không đang trong chuỗi bỏ tập của UC-04.2. |

**Main Flow**
1. `RoadmapLifecycleWorker` kiểm tra Signal B2 theo từng slot trong hồ sơ, cùng lượt với B1 (B1 được ưu tiên).
2. System tạo đề xuất check-in B2 cho slot có chuỗi lỡ dài nhất (hoà thì chọn slot sớm nhất trong tuần), hiện thẻ trên Home và gửi 1 push.
3. User chọn:
   - **Dời slot** sang thứ khác (giữ giờ; chỉ các thứ chưa có slot trùng giờ) → Profile thay slot và phát `ProfileUpdated`; Coaching xếp lại các buổi chưa tập theo slot mới.
   - **Bỏ hẳn slot** (chỉ khi còn ≥ 2 slot) → Profile xóa slot và phát `ProfileUpdated`; Coaching xếp lại như trên.
   - **Giữ nguyên** (hoặc đóng thẻ) → giữ nguyên, không bao giờ hỏi lại về slot này.

**Error / Edge Cases**
- E1: Không còn thứ nào hợp lệ để dời → chỉ hiện "Bỏ hẳn" và "Giữ nguyên".
- E2: Slot đã bị user tự đổi trong hồ sơ trước khi trả lời → đề xuất rút lại thành `WITHDRAWN`, không đổi gì.
- E3: Gọi Profile thất bại → đề xuất vẫn chờ, thẻ cho thử lại.
- E4: User không trả lời → thẻ vẫn nằm trên Home, không gửi nhắc. Đề xuất tự rút lại (`WITHDRAWN`) khi user tập đúng slot đó, hoặc khi xuất hiện chuỗi B1 (B1 thay thế). Bị rút lại không tính là từ chối: slot chỉ được đề xuất lại khi có thêm buổi lỡ mới ở slot đó.

**Domain Events**: `CheckInProposed`, `ProfileUpdated` (từ Profile), `RoadmapAdjusted` (khi xếp lại xong)

---

### UC-04.4 AdHocWorkout — Tập ngoài lịch (Unscheduled Workout)

| | |
|---|---|
| **Actor** | User, Mobile App, Coaching Context |
| **Precondition** | User chọn tập ngoài lịch (tập vào ngày nghỉ hoặc tập buổi thứ 2+ trong ngày). |

**Main Flow**
1. User chọn bài tập ngoài lịch theo 1 trong 2 tùy chọn:
   - **Tự chọn bài tập**: Chọn danh sách bài tập trực tiếp từ Exercise Catalog.
   - **Nhấn nút "Tạo bài tập"**: Nhập thông tin tùy chọn (nhóm cơ, thời lượng, cường độ). Mobile App gọi trực tiếp API `SuggestAdHocSession` (function tư vấn đồng bộ) để nhận gợi ý giáo án JIT.
2. System tạo `SessionPlan` (`source = USER_ADHOC`, `status = PENDING`) và trả về `plan_id`.
3. User thực thi buổi tập như bình thường.

**Domain Events**: `SessionPlanExecuted`

---

### UC-04.5 DetectSignalB4 — Cơ bắp bị chai lỳ (Plateau)

| | |
|---|---|
| **Actor** | System (AI Coach) |
| **Precondition** | Sức mạnh ước tính (1RM) của bài tập chính không tăng trong 2 tuần liên tiếp (chỉ tính các tuần có $SCR \ge 80\%$). |

**Main Flow**
1. `AdaptiveCoachEngine` phát hiện Signal B4 khi kết thúc buổi tập cuối Tuần 2.
2. System gửi Push Notification / In-App Alert thông báo cho User.
3. Khi User tương tác qua gRPC Stream, System đề xuất 3 phương án phá Plateau:
   - (a) Đổi biến thể bài tập tương đương.
   - (b) Điều chỉnh dải Rep/Set (VD: chuyển từ 8–10 reps sang 4–6 reps heavy).
   - (c) Thay đổi thứ tự bài tập trong buổi tập.
4. User chọn phương án và bấm Confirm ➔ System cập nhật `prescription` trong `SessionPlan` của các tuần tới.

**Error / Edge Cases**
- E1: User không tương tác ➔ Tự động áp dụng đổi biến thể bài tập tương đương cho tuần tới.

**Postcondition**: Bài tập tuần tới được làm mới để phá vỡ giai đoạn đình trệ.

**Domain Events**: `RoadmapAdjusted`

---

### UC-04.6 AdaptPostInjuryRecovery — Thích ứng sau phục hồi chấn thương

| | |
|---|---|
| **Actor** | System (AI Coach) |
| **Precondition** | Một chấn thương được xác nhận phục hồi (`recovered`). |

**Main Flow**
1. System áp dụng cơ chế bảo vệ trong **3 buổi tập đầu tiên** liên quan đến nhóm cơ của khớp vừa phục hồi:
   - Giới hạn mức tạ gợi ý tối đa không vượt quá **50%** mức tạ PR trước chấn thương.
   - Ưu tiên gợi ý bài Bodyweight hoặc Machine/Cable (đường chuyển động cố định).
2. Với mỗi buổi tập bảo vệ hoàn thành:
   - Nếu đạt $RPE \le 7$ (với bài dùng AI Camera bổ sung thêm $Form\ Score \ge 80\%$) ➔ Ghi nhận 1 buổi bảo vệ thành công.
3. Sau khi hoàn thành đủ 3 buổi bảo vệ đạt chuẩn ➔ System mở lại cơ chế Progressive Overload bình thường.

**Error / Edge Cases**
- E1: Sau 3 buổi mà $RPE > 7$ hoặc $Form\ Score < 80\%$ ➔ Kéo dài giai đoạn bảo vệ cho đến khi đạt đủ điều kiện an toàn.

**Postcondition**: Người tập quay lại chu kỳ tăng tải bình thường sau khi phục hồi an toàn.

**Domain Events**: `RoadmapAdjusted`
