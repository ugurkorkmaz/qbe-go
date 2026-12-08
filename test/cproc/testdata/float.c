#include <stdio.h>
int main(void) {
    double d = 1.5;
    float f = 2.25f;
    for (int i = 0; i < 4; i++) d = d * 1.5 + f;
    printf("%.3f %d %d\n", d, d > 10.0, (int)f);
    return 0;
}
