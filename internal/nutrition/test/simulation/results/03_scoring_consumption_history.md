# BẢNG GHI LỊCH SỬ TIÊU THỤ & HỆ SỐ SUY GIẢM (MÔ HÌNH MỚI - MEAL_LOGS)

> Mô hình mới không dùng bảng lockout mà đọc trực tiếp từ `meal_logs` và tính suy giảm hàm mũ:
> $$R(i) = \sum_{k=1}^n s(i, i_k) e^{-\Delta t_k / \tau}$$ với $\tau = 2.0$ ngày.

| STT | Món ăn | Danh sách nguyên liệu | Ngày tiêu thụ | Phạt lặp lại sau 1 ngày (e^-1/2) | Phạt lặp lại sau 3 ngày (e^-3/2) | Phạt lặp lại sau 5 ngày (e^-5/2) |
| :---: | :--- | :--- | :---: | :---: | :---: | :---: |
| 1 | Fresh skinless chicken breast | Fresh skinless chicken breast | 2026-11-02 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 2 | Quick oats | Quick oats | 2026-11-02 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 3 | Lean pork tenderloin | Lean pork tenderloin | 2026-11-02 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 4 | Whole wheat bread | Whole wheat bread | 2026-11-02 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 5 | Fresh ocean tuna | Fresh ocean tuna | 2026-11-03 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 6 | Rolled oats | Rolled oats | 2026-11-03 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 7 | Boneless chicken thigh | Boneless chicken thigh | 2026-11-03 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 8 | Buckwheat | Buckwheat | 2026-11-03 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 9 | Canned tuna in spring water | Canned tuna in spring water | 2026-11-04 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 10 | Boiled chickpeas | Boiled chickpeas | 2026-11-04 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 11 | Turkey fillet | Turkey fillet | 2026-11-04 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 12 | Boiled red beans | Boiled red beans | 2026-11-04 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 13 | Seitan | Seitan | 2026-11-05 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 14 | Quick oats | Quick oats | 2026-11-05 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 15 | Grilled chicken wings | Grilled chicken wings | 2026-11-05 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 16 | Red lentils | Red lentils | 2026-11-05 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 17 | Skinless duck meat | Skinless duck meat | 2026-11-06 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 18 | White sandwich bread | White sandwich bread | 2026-11-06 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 19 | Lean ground chicken | Lean ground chicken | 2026-11-06 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 20 | Whole wheat bread | Whole wheat bread | 2026-11-06 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 21 | Sea bass | Sea bass | 2026-11-07 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 22 | Rolled oats | Rolled oats | 2026-11-07 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 23 | Lean pork tenderloin | Lean pork tenderloin | 2026-11-07 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 24 | Boiled black beans | Boiled black beans | 2026-11-07 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 25 | Fresh ocean tuna | Fresh ocean tuna | 2026-11-08 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 26 | Quick oats | Quick oats | 2026-11-08 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 27 | Boneless chicken thigh | Boneless chicken thigh | 2026-11-08 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
| 28 | Buckwheat | Buckwheat | 2026-11-08 | 0.607 (-39%) | 0.223 (-78%) | 0.082 (-92%) |
