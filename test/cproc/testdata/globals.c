#include <stdio.h>
struct G { int a; long b; } g = {3, 9};
static int *pa = &g.a;
int main(void) {
    struct G *p = &g;
    *pa += 4;
    p->b *= 2;
    printf("%d %ld\n", g.a, g.b);
    return 0;
}
