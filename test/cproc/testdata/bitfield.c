#include <stdio.h>
struct bits { unsigned a:3; signed b:5; unsigned c:7; };
int main(void) {
    struct bits x = {5, -7, 99};
    x.a += 2;
    x.b -= 1;
    x.c ^= 3;
    printf("%u %d %u\n", x.a, x.b, x.c);
    return 0;
}
