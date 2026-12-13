# Coaching & Planning Context — Technical Design Document

## 1. Luồng Vận hành Tổng quan (Core Operating Architecture)

Cả 4 luồng nghiệp vụ chính của phân hệ Coaching đều vận hành theo nguyên tắc tự động hóa trơn trượt:

```mermaid
flowchart LR
    A[Start Request / Event] --> B[Build Context]
    B --> C[AI Coach Agent]
    C -->|Thiếu thông tin| D[Hỏi thêm Question]
    D --> E[Nhận Answer]
    E --> C
    C --> F[Guardrail Engine]
    F -->|Vi phạm| C
    F -->|Đạt An toàn| H[Lưu DB PostgreSQL]
    H --> I[SAVED & Event Outbox]
```

### 🟢 Core Flow 1 — Khởi tạo Lộ trình 4 tuần (`Initiate Roadmap`)
- **Kích hoạt khi**: Học viên hoàn thành Onboarding / cập nhật hồ sơ đủ điều kiện.
- **Context Backend build**: Hồ sơ, mục tiêu (`primary_goal`), thiết bị (`available_equipment`), lịch rảnh (`available_slots`), chấn thương active.
- **Agent suy luận**: Tạo Lộ trình 4 tuần (`Roadmap`), các `WeekPlan` (phân bổ pha: Accumulation, Overload, Peak, Deload), `DayPlan` và **sinh sẵn toàn bộ 28 giáo án `SessionPlan`** ở trạng thái `PENDING`.
- **Guardrail**: Kiểm tra trần 6 buổi/tuần, ngày nghỉ bắt buộc, kiểm soát chấn thương.
- **Lưu DB (`SAVED`)**: Ghi toàn bộ cây đối tượng 4 tầng vào PostgreSQL và phát event `RoadmapInitiated`.

---

### 🔵 Core Flow 2 — Thực thi Buổi tập (`Execute Session Plan`)
- **Kích hoạt khi**: Học viên chuẩn bị tập hoặc hoàn thành buổi tập hôm nay.
- **Quy trình thực thi**:
  1. **Xem giáo án**: App đọc `SessionPlan` đang `PENDING` hôm nay có sẵn trong DB để hiển thị bài tập, set, rep, mức tạ gợi ý và target RPE. *(Không cần gọi AI Agent)*.
  2. **Tập luyện**: Học viên tập dưới camera/app. Khi hoàn thành, `Workout Execution Context` phát event `WorkoutSessionCompleted`.
  3. **Nghiệm thu & Cập nhật**: `Coaching Context` tính toán $SCR$ và $\Delta RPE$, cập nhật trạng thái `SessionPlan.status` từ `PENDING` $\rightarrow$ **`COMPLETED`**, và phát event `SessionPlanExecuted`.

---

### ⚪ Core Flow 2.1 — Mở App ngoài giờ tập
1. Khi hết plan, ngày rest, hoặc ngoài roadmap.
2. Chọn list bài tập: **tự chọn** (FE gọi Exercise catalog) hoặc **yêu cầu Coach AI gợi ý** (FE gọi Coaching `SuggestAdHocSession` — read-only, không lưu DB).
3. User được chỉnh sửa list (swap/add/remove/đổi sets/weight) trước khi bắt đầu.
4. Bấm "Bắt đầu tập" → FE gọi Workout Execution.
5. Workout Execution khởi tạo buổi tập và phát event **`AdHocWorkoutStarted`** *(tracked ở #171)*. Coaching Context lắng nghe, tạo mới `SessionPlan status=PENDING` (`is_ad_hoc = true`) kèm `prescription` mục tiêu đã chọn và lưu vào PostgreSQL. `plan_id` do Workout Execution tự sinh được adopt làm `session_plan_id`.
6. Khi kết thúc buổi tập, Workout Execution phát event **`AdHocWorkoutCompleted`** *(hoặc `WorkoutSessionAborted`)*.
7. Coaching Context lắng nghe, nghiệm thu cập nhật trạng thái `SessionPlan status=COMPLETED` *(hoặc `ABORTED`)* trong PostgreSQL, **tính toán $SCR$ và $\Delta RPE$** giống với luồng nghiệm thu buổi tập chuẩn. *(Không phát `RoadmapAdjusted`, không apply BR-AC-01)*.

---

### 🟡 Core Flow 3 — Điều chỉnh Lịch tập (`Regenerate Schedule`)
- **Kích hoạt khi**: Học viên chủ động bấm nút yêu cầu sửa lịch (VD: giảm số buổi/tuần, đổi ngày cố định, đổi mục tiêu, yêu cầu Deload).
- **Context Backend build**: `Roadmap` active, `WeekPlan` hiện tại, tiến độ đã tập, yêu cầu của user.
- **Sau khi qua Guardrail (`SAVED`)**:
  - Giữ nguyên các buổi đã tập xong (`status = COMPLETED`).
  - Re-generate lại toàn bộ các `WeekPlan` và `SessionPlan` chưa tập trong tương lai (`status = PENDING`).

---

### 🔴 Core Flow 4 — Phản ứng theo Tín hiệu & Sự kiện (`React to Signals & External Events`)
- **Kích hoạt khi**: Backend nhận Event từ context khác hoặc phát hiện các Tín hiệu thích ứng:

| Signal / Event | Nguồn Event (Context) | Quy tắc Nghiệp vụ (SSOT) | Tóm tắt Xử lý |
|---|---|---|---|
| `ProfileUpdated` | `Profile Context` | [FR-AC-06](../../../docs/NGHIEP_VU_COT_LOI_BABOK.md#L81) | Re-generate giáo án tất cả các buổi chưa tập trong 4 tuần (`scheduled_date >= today` & `PENDING`) phù hợp với dụng cụ/lịch rảnh mới |
| `InjuryReported` | `Profile Context` | [FR-AC-03](../../../docs/NGHIEP_VU_COT_LOI_BABOK.md#L78) | Khóa bài vi phạm tác động vào vùng chấn thương, Agent tìm bài thay thế an toàn |
| `InjuryRecovered` (Post-Injury) | `Profile Context` | [BR-AC-09](../../../docs/NGHIEP_VU_COT_LOI_BABOK.md#L144) | Áp dụng cơ chế bảo vệ 3 buổi đầu ($\le 50\%$ tạ PR, Machine/Cable, $RPE \le 7$) |
| B1 — Bỏ tập liên tiếp | `Coaching Context` | [BR-AC-05](../../../docs/NGHIEP_VU_COT_LOI_BABOK.md#L140) | Đề xuất check-in: đồng ý thì code giảm tải các buổi training chưa tập trong 7 ngày tới, trừ tuần DELOAD (−30% set chính, −10% tạ theo nấc, RPE về đáy pha; không gọi AI); không tự đổi lịch khi chưa đồng ý |
| B2 — Schedule mismatch | `Coaching Context` | [BR-AC-06](../../../docs/NGHIEP_VU_COT_LOI_BABOK.md#L141) | Đề xuất check-in theo slot: dời hoặc bỏ slot trong hồ sơ (qua `ProfileUpdated`); từ chối thì không hỏi lại slot đó |
| B3 — Tập ngoài lịch (Unscheduled Workout) | `Workout Execution` | [BR-AC-07](../../../docs/NGHIEP_VU_COT_LOI_BABOK.md#L142) | Check-in phân loại 3 nguyên nhân (quá nhẹ, thừa thời gian, quá sức/nguy hiểm) |
| B4 — Chai lỳ cơ (Plateau) | `Workout Execution` | [BR-AC-08](../../../docs/NGHIEP_VU_COT_LOI_BABOK.md#L143) | Đổi biến thể bài tập tương đương, điều chỉnh rep/set, hoặc đổi thứ tự bài |
| Trigger A — Đánh giá định kỳ | `Coaching Context` | [BR-AC-04](../../../docs/NGHIEP_VU_COT_LOI_BABOK.md#L139) | Tính $SCR$ và $\Delta RPE$: khi $SCR \ge 80\%$ và $\Delta RPE \le -1.0$ thì code tự tăng tải theo double progression (không gọi AI, tăng rep trong dải 4–6, 8–12 hoặc 15–20; chạm đỉnh dải thì lên 1 nấc tạ và rep về đáy dải); Deload tuần kế tiếp bằng code (không gọi AI) khi 3 buổi vượt RPE kê cao nhất ≥ 1 hoặc $\Delta RPE \ge +2.0$ (tái sử dụng easeSession: −30% set chính, −10% tạ theo nấc, RPE về đáy pha không nâng RPE bài chấn thương, bỏ qua buổi đã Eased); luôn clamp mọi buổi sắp tới về trần PR +30% trước Guardrail; chỉ gọi AI khi $SCR < 50\%$ 2 tuần liên tiếp (Express 30 phút) |

---

## 3. Hexagonal Architecture (Ports & Adapters) Structure

Module `internal/coaching/` được đóng gói độc lập theo mô hình Hexagonal Architecture. Toàn bộ agent-implementation (prompts, schemas, LLM adapter, retry loop, MCP-style tools) được gom vào 1 sub-module `agent/` sao cho coaching chỉ phụ thuộc vào 1 facade mỏng — có thể tách agent sang `internal/agent/` (hoặc repo/service khác) mà không đụng business code.

> **Trạng thái:** Đây là cấu trúc đích. Refactor **chưa** thực hiện — code hiện tại còn phân tán (`application/contextbuilder/`, `infrastructure/ai/`, `infrastructure/guardrail/`, `application/port/coach_agent.go`).

```text
internal/coaching/
├── domain/                         # Core Domain Logic (No external imports, No ORM tags)
│   ├── roadmap/                    # Aggregate Root: Roadmap, WeekPlan, DayPlan, SessionPlan
│   ├── service/                    # Domain Services: AdaptiveCoachEngine, OverloadValidator
│   ├── guardrail/                  # Business rules BR-AC-01/02/09 (pure, no I/O)
│   └── event/                      # Domain Events: RoadmapInitiated, RoadmapAdjusted
├── application/                    # Application Layer (Use Cases, Commands, Queries)
│   ├── command/                    # InitiateRoadmapHandler, RegenerateScheduleHandler
│   ├── query/                      # GetActiveRoadmapHandler, GetSessionPlanHandler
│   ├── coachinput/                 # Assembler: Profile + sessions + roadmap snapshot → agent.CoachInput
│   └── port/                       # Primary & Secondary Ports (Interfaces, incl. Coach facade)
├── agent/                          # Self-contained AI agent module (extractable)
│   ├── coach.go                    # Facade — impl of application/port.Coach
│   ├── input.go                    # CoachInput (input contract)
│   ├── output.go                   # AdHocHint, SuggestedSession
│   ├── flow/                       # Per-agent definitions — source of truth cho "agent nào có tool gì"
│   │   ├── flow.go                 #   type Flow { Name, Prompt, Schema, Tools, MaxRetries }
│   │   ├── initiate_roadmap.go
│   │   ├── regenerate.go
│   │   ├── adapt.go
│   │   └── suggest_ad_hoc.go
│   ├── prompt/                     # Prompt templates (//go:embed .tmpl files)
│   ├── schema/                     # JSON output schemas
│   ├── tool/                       # Go-native tools; LLM adapter expose theo protocol nhà cung cấp
│   │   ├── tool.go                 #   interface Tool + Registry
│   │   ├── check_prescription.go   #   wrap domain/guardrail
│   │   ├── lookup_pr.go
│   │   ├── query_history.go
│   │   └── exercise_catalog.go
│   ├── llm/                        # LLM client abstraction
│   │   ├── client.go               #   interface Client { Complete(ctx, req) (Resp, error) }
│   │   ├── anthropic/              #   provider adapter (stub)
│   │   ├── openai/                 #   provider adapter (stub)
│   │   └── mock/                   #   deterministic mock cho test
│   └── runtime/                    # Generic execution loop
│       ├── runner.go               #   render prompt → llm.Complete → guardrail check → retry
│       └── feedback.go
├── infrastructure/                 # Infrastructure Layer (Adapters)
│   └── persistence/                # PostgreSQL Repository & GORM/SQL Mappers
└── transport/                      # Transport Layer
    └── grpc/                       # gRPC Server implementation (CoachingServiceServer)
```


---

## 4. Danh mục Agent Tools Thiết yếu

| Tên Tool | Chức năng chính |
|---|---|
| `scale_volume_intensity` | Điều chỉnh % tạ, rep, set hàng loạt trên các buổi `PENDING` |
| `shift_session_slots` | Dời lịch các buổi `PENDING` sang ngày rảnh khác |
| `search_eligible_exercises` | Tìm bài tập hợp lệ theo thiết bị & nhóm cơ |
| `replace_injured_exercises` | Tìm bài tập thay thế an toàn né vùng chấn thương |
| `get_exercise_history` | Đọc lịch sử 1RM & tạ PR gần nhất |

---

## 5. Danh mục Sự kiện Bất đồng bộ (Event Integration Contracts)

### Consumed Events (Sự kiện đầu vào)
- `contracts.supporting.profile.v1.event.ProfileCompletedEventPayload` $\rightarrow$ Kích hoạt `InitiateRoadmap`.
- `contracts.supporting.profile.v1.event.ProfileUpdated` $\rightarrow$ Kích hoạt `RegenerateSchedule` (FR-AC-06).
- `contracts.supporting.profile.v1.event.InjuryReported` / `InjuryRecovered` $\rightarrow$ Kích hoạt thích ứng chấn thương.
- `contracts.core.workout_execution.v1.event.WorkoutSessionCompleted` $\rightarrow$ Nghiệm thu `SessionPlan` (`status = COMPLETED`) và tính $SCR$, $\Delta RPE$.
- **`contracts.core.workout_execution.v1.event.WorkoutSessionAborted`** $\rightarrow$ **Cập nhật `SessionPlan.status = ABORTED`** khi học viên bỏ dở buổi tập / bị timeout.
- **`contracts.core.workout_execution.v1.event.AdHocWorkoutStarted`** *(dự kiến — phase-2, tracked ở #171)* $\rightarrow$ **Lưu mới** `SessionPlan` vào Roadmap `ACTIVE` với `status = PENDING` (`is_ad_hoc = true`) cho buổi tập ngoài lịch (Flow 2.1). `plan_id` do Workout Execution tự sinh khi user bấm "Bắt đầu tập" $\rightarrow$ Coaching adopt làm `session_plan_id`.
- **`contracts.core.workout_execution.v1.event.AdHocWorkoutCompleted`** *(dự kiến — phase-2, tracked ở #171)* $\rightarrow$ **Cập nhật** `SessionPlan.status = COMPLETED` trong PostgreSQL cho buổi tập ngoài lịch (Flow 2.1), **tính toán $SCR$ và $\Delta RPE$** giống buổi tập chuẩn. *(Không phát `RoadmapAdjusted`, không apply BR-AC-01)*.

### Produced Events (Sự kiện đầu ra)
- `contracts.core.coaching.v1.event.RoadmapInitiatedEventPayload` $\rightarrow$ Báo tin khởi tạo Lộ trình 4 tuần.
- `contracts.core.coaching.v1.event.RoadmapAdjustedEventPayload` $\rightarrow$ Báo tin re-generate giáo án tương lai.
- `contracts.core.coaching.v1.event.SessionPlanExecutedEventPayload` $\rightarrow$ Báo tin hoàn thành buổi tập (kèm chỉ số $SCR$ & $\Delta RPE$).
