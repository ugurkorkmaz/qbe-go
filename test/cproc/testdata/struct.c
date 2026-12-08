#include <stdio.h>
struct pair { int a; long b; };
struct box { struct pair p; int v[4]; };
static struct pair make(int a, long b) { struct pair p = {a, b}; return p; }
int main(void) {
    struct box b = {make(3, 9), {1, 2, 3, 4}};
    struct pair *p = &b.p;
    printf("%d %ld %d %d\n", p->a, p->b, b.v[1], b.v[3]);
    return 0;
}
