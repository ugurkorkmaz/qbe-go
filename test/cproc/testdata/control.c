#include <stdio.h>
static int classify(int x) {
    switch (x) {
    case 0: return 10;
    case 1: return 20;
    case 2: return 30;
    default: return x > 10 ? 40 : 50;
    }
}
int main(void) {
    int s = 0;
    for (int i = 0; i < 14; i++) if (i & 1) s += classify(i % 4);
    printf("%d\n", s);
    return 0;
}
