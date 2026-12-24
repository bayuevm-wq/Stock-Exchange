// coalesce menggabungkan pemanggilan yang berdekatan menjadi satu. run tidak
// pernah berjalan bersamaan, dan pemanggilan yang datang selagi run berjalan
// selalu disusul satu run lagi, jadi keadaan terakhir ikut dimuat.
export function coalesce(run: () => Promise<unknown>, delay = 250) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let running = false;
  let again = false;

  const schedule = () => {
    if (timer !== undefined) return;
    timer = setTimeout(async () => {
      timer = undefined;
      if (running) {
        again = true;
        return;
      }
      running = true;
      try {
        await run();
      } finally {
        running = false;
        if (again) {
          again = false;
          schedule();
        }
      }
    }, delay);
  };
  return schedule;
}
