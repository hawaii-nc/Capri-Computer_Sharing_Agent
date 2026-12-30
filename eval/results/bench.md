# Benchmark, 2026-12-28

aarch64, 2 cores, no GPU, Linux VM. Pi agent and host app on the same machine, over loopback, job images already downloaded, owner's clicks scripted. No Raspberry Pi, USB cable or real person involved. Saves every 2 s; one epoch takes roughly 0.6 s (0.45 s of training plus a 0.15 s pause added to spread the kills out).

| Measure | Median | Range | Runs |
|---|---|---|---|
| train_direct_container_s | 24.119 | 24.076 to 24.357 | 5 |
| train_through_capri_s | 24.059 | 23.99 to 24.413 | 5 |
| train_only_s | 21.38 | 21.344 to 21.558 | 5 |
| launch_to_first_output_s | 0.264 | 0.218 to 0.276 | 5 |
| epochs_repeated_after_unplug_of_80 | 1.0 | 0 to 3.0 | 10 |
| results_return_MB_per_s_incl_teardown | 280.155 | 201.237 to 364.947 | 5 |
