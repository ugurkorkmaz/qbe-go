#include <stdarg.h>
#include <stdio.h>
static long sum(int n, ...) {
    va_list ap; va_start(ap, n);
    long s = 0;
    for (int i = 0; i < n; i++) s += va_arg(ap, int);
    va_end(ap);
    return s;
}
int main(void) {
    printf("%ld %ld\n", sum(4, 1, 2, 3, 4), sum(2, 10, 20));
    return 0;
}
